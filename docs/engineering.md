# 前后端实施设计

## 1. 运行边界

**模块独立开发，应用统一运行。** Go 后端按业务分包，HTTP 和后台任务都是应用入口。普通调用直接使用 Go 函数，外部依赖由调用方声明小接口或函数参数。应用启动时集中装配。首版不需要为每个模块配置服务地址、独立进程、消息队列或文件管道。

| 模块 | 对外提供 | 负责写入 | 约束 |
|---|---|---|---|
| 身份与名册 | 已核验的账号映射、角色判断 | 队员与账号 | 不读平台页面，不判断成绩 |
| 平台接入 | 单个 OJ 的标准赛历、提交页与榜单 | 无业务表写权限 | 返回数据和错误，不依赖评价规则 |
| 导入 | 批次校验、名册匹配、成绩预览 | 导入批次与暂存数据 | 确认前不改变正式成绩 |
| 训练 | 场次、参赛成绩、点名与任务 | 训练事实 | 通过本模块的操作更正事实并留审计 |
| 竞赛表现 | 系列识别、权重、分平台和合计表现 | 单场计分设置、修订原因 | 不修改成绩、出勤或选拔口径 |
| 评估 | 成长、考核与选拔结果 | 版本化报告快照 | 只读已确认事实，不访问 OJ，不修改原始成绩 |
| 调度 | 领取、重试和结束任务 | 后台作业 | 按来源限制并发，每个任务独立提交或失败 |

共享一个 PostgreSQL 实例。表的写入由所属模块负责，跨模块查询使用稳定的读模型。需要原子提交时，由应用层编排同一事务内的模块操作。Vue 按训练、成长、考核、选拔划分页面和请求，各页面只依赖公开 API，避免把所有状态放进同一个全局对象。

### 从赛历到计分

1. [赛程调度器](../server/internal/syncer/feeds.go)按平台领取公开赛历的刷新租约。平台适配器只返回编号、标题、时间、系列与赛制。[自动收录](../server/internal/contests/discovery.go)按平台和外部编号检查已存在的个人赛，同一轮不同编号的比赛可以独立存在。赛程不生成应到记录。
2. [终榜调度器](../server/internal/syncer/boards.go)仅为该平台有核验账号的队伍请求近期终榜。[成绩缓存](../server/internal/contests/collection.go)保留已匹配的个人行和题目映射。校验过期的任务和绑定变化，锁定时按场次、自动采集状态的顺序加锁。校队之外的参赛者不持久化。
3. 教练打开预览后，导入服务生成与操作者、缓存版本、题目映射和成员绑定相关的确认令牌。核对无误后才可导入并定榜。更换绑定、重新采集或更正结果时都重新检查令牌。
4. [计分服务](../server/internal/performance)在评估查询的事务内读取有效赛果。难度档与计分满分来自平台分级建议或单场调整。加权前先核实分母及重复赛事。全队读摘要，个人读逐场明细，正式发布时保存计算依据。选拔、考勤和日常首解保持独立。

### 成绩预览与回放

教练选择同步榜单后，HTTP 接口返回作业编号。[调度模块](../server/internal/syncer/worker.go)根据比赛查找平台和外部编号，请求终榜，检查作业租约和参赛名单，然后调用 [PreviewStandings](../server/internal/contests/preview.go)。排队和执行时都检查权限。自动同步和教练上传的文件共用预览校验与确认逻辑。

[PrepareStandings](../server/internal/ingestion/standings.go) 接收榜单快照和队员查找函数。它一次读取输入，依次匹配名册、去重和校验，返回结构化的单场预览。名册可以来自 [ReadRoster](../server/internal/ingestion/roster.go)，也可以由应用预先从数据库加载并提供查询函数。后续训练模块可直接使用预览中的行。需要导出时才调用 `WriteCSV`。

```go
preview, err := ingestion.PrepareStandings(input, members, ingestion.Options{})
if err != nil {
    return err
}
// 调用方核对 preview.Platform、preview.Contest 和目标场次，再展示 preview.Rows。
```

外部采集走[服务端集中采集流程](collection.md)。后台任务调用平台注册表，前端只请求校队服务。以上函数负责已有 JSONL 个人榜单的预览，命令行工具可用于核对历史批次。远程适配器直接返回 Go 结构体，在线服务不依赖这些工具。

### 教练补录历史成绩

```mermaid
sequenceDiagram
    actor Coach as 教练
    participant Vue as Vue 导入页
    participant API as Go API
    participant I as 导入模块
    participant T as 训练模块
    participant DB as PostgreSQL
    Coach->>Vue: 选择已建的个人赛与成绩表
    Vue->>API: POST /imports/preview
    API->>I: 传入文件和目标场次
    I->>I: 匹配名册、校验场次和成绩
    I-->>API: 返回预览或本批错误
    API-->>Vue: 展示差异与待核项
    Coach->>Vue: 核对后确认
    Vue->>API: POST /imports/{batchId}/confirm + If-Match
    API->>I: 核对批次、权限和版本
    I->>T: 提交已确认的标准成绩
    T->>DB: 同一事务写入赛果、批次和审计
    API-->>Vue: 返回已确认批次
    Vue->>API: 重新查询成长、考核或选拔
    API->>DB: 读取视图、待核项和最近一次成功时间
    API-->>Vue: 数值、样本量、来源和缺失原因
```

### 代码目录

```text
api/openapi.yaml              HTTP 契约
db/                           基线 DDL、读模型与顺序迁移
server/
  cmd/acm/                    启动服务、迁移、创建初始账号
  cmd/acm-roster/             关联名册
  cmd/acm-dedupe/             去重
  cmd/acm-results/            转换标准 CSV
  internal/
    snapshot/                 共享 JSONL 记录契约
    identity/                 本地会话、队员与平台账号
    platform/                 能力声明与只读注册表
    adapters/                 平台配置及专属实现
      codeforces/             公开提交、赛程与终榜
      nowcoder/               牛客赛程与赛时总榜
    ingestion/                历史榜单核对与转换
    contests/                 自动收录、个人赛、名单、点名与成绩复核
    series/                   两平台的系列与分区名称识别
    performance/              逐场难度设置、分平台与合计表现
    problem/                  平台题号与统一题目映射
    training/                 练习、补题、凭证与小结
    evaluation/               成长、考核与全队概览
    selection/                选拔试算与三人覆盖
    reports/                  报告、异议与审计摘要
    syncer/                   后台调度、任务租约与重试
    httpapi/                  同源静态站点、路由和平台目录
    httpx/                    请求身份、响应、错误和审计
    store/                    pgx 连接池与迁移管理
web/src/
  api/                        身份状态和 HTTP 客户端
  features/                   各业务页面与私有组件
  components/                 复用组件
  shared/                     格式化、请求状态与导航辅助
  router.ts                   路由和角色元数据
```

### 故障影响范围

平台回调返回错误时丢弃本次不完整数据。[注册表](../server/internal/platform/registry.go)在调用边界捕获同一 goroutine 内的适配器 panic，并将其转成带平台与操作名的错误。已取消的请求不会启动采集，取消后迟到的结果也不会用于推进游标。每个导入批次使用自己的[去重状态](../server/internal/ingestion/dedupe.go)，冲突不会留下半份预览。

进程内模块仍共享内存与数据库。超时依赖客户端遵守 context，注册表无法中断忽略取消信号的代码，也无法隔离进程崩溃。各平台的赛程与账号作业分开执行，同一平台共用客户端和频率限制。若后台采集持续占用内存或影响 API 可用性，可将采集任务单独部署为服务端 Worker。

## 2. Vue 信息架构

工作台使用 Vue 3、TypeScript、Vite 和 Vue Router 的 Hash 路由。队员与教练登录后进入相应的总览，管理员进入成员管理。权限由后端逐项检查。

| 路由 | 首屏 | 主要交互 |
|---|---|---|
| `/overview` | 首解趋势、待办、近期比赛 | 切换时间范围，查看指标解释 |
| `/contests`、`/contests/:id` | 赛程、应到名册、总榜和逐题成绩 | 自动赛程、设置应到、点名、计分调整、导入、定榜与补题 |
| `/training` | 任务、补题与小结 | 上传完成说明，复核证据，访问原题 |
| `/evaluation` | 成长、竞赛表现、专题、出勤和任务统计 | 教练切换队员，复核来源，发布个人报告 |
| `/selections` | 指定场次、可比人数、缺场列表、逐场分数 | 勾选三人查看覆盖情况，发布试算快照 |
| `/reports`、`/reports/:id` | 报告、待处理更正及教练审计摘要 | 查阅历史、批量核对周报、处理更正申请 |
| `/members`、`/accounts` | 登录身份、平台账号和核验状态 | 添加成员、批量入队、重置密码、绑定、核验、同步或停用 |
| `/operations` | 来源状态、覆盖情况、终榜缓存与作业统计 | 管理员和教练查看汇总，教练可跳转核对名册和训练赛 |

- 使用 Vue 组合式函数管理请求状态。用 CSS 变量切换主题，SVG 绘制趋势图，Lucide 提供图标。表格和输入组件按场次、队员和核验流程复用。
- [API 客户端](../web/src/api/client.ts)统一处理超时、登录过期、CSRF 与错误编号。与 [OpenAPI](../api/openapi.yaml) 核对请求和响应。公式保留在后端，前端展示分子、分母、来源和缺失原因。

## 3. 数据模型和写入原则

[基线 SQL](../db/schema.sql) 使用单校名册。`member` 表示个人，`team_roster` 表示某场临时组队。成员换组或转年级不会改写过往阵容。若将来服务多所学校，必须在开放第二所学校前增加租户边界、联合唯一约束和跨校访问测试。

| 数据域 | 核心关系 | 约束 |
|---|---|---|
| 账号 | `member → oj_account → submission` | 一个活跃平台身份只能归一人。CF handle 统一大小写。更名需复核，保留历史映射和变更记录 |
| 题目 | `problem_ref → problem ← contest_problem` | 平台题号和场内题号分开。CF 用题集命名空间、contestId 和 index，缺少稳定题号进入待核 |
| 比赛 | `contest → result → result_cell` | 个人每场至多一条结果。团队结果的 member_id 必须为空，成员在 team_roster。只有总榜时不填单题 |
| 训练 | `attendance`、`task`、`training_log` | 手工排期时设置应到，自动场次另行指定。每人每题每次布置一行。补题关联原场次和题目 |
| 选拔 | `selection → selection_member / selection_round` | 固定候选人和场次。数据库禁止团队赛，应用拒绝虚拟赛和重复使用同一场 |
| 赛程与计分 | `contest_feed`、`contest_automation`、`contest_scoring` | 采集状态与比赛审批分开。计分设置按版本检查，保留更改依据 |
| 来源与修订 | `source_batch`、`audit_event`、`job`、`report_snapshot` | 事实可更正，审计和正式快照只追加。批次限定来源、业务范围和内容版本 |

**查询和发布。** [统计 SQL](../db/metrics.sql) 中，`practice_day` 和 `first_observed_solve` 用于个人成长，`solo_topic_opportunity` 用于逐题证据，`assessment_counts` 返回到期计数，`selection_summary` 比较同场有效记录，`lineup_coverage` 对三人逐题计算覆盖。题单核对完整后才设置 `problem_list_verified`。题单不全的场次仍可凭有效个人名次参与同场选拔。牛客使用包含正式和打星参赛者的赛时总榜。

日常查询直接读视图。发布时采用同一事务的一致性快照，固化最小证据、映射、人数、缺失项、规则参数和输出结果。历史查看直接返回发布值。变更后重新复核发布，保留旧版。

**写入幂等。** 同步依靠平台和外部提交 ID，批量成绩依靠场次和参赛单位，补题依靠人、场次和题号。禁止按姓名、题目标题或同一天进行模糊去重。同一事务写入训练事实、来源批次和审计。实时统计读取视图与查询，历史报告以追加新版本的方式修订。

## 4. 平台适配与调度

遵循[平台接入规范](platforms.md)。每个适配器只实现有条件支持的能力。前端从平台目录读取能力，服务端对所有请求和任务再次校验。按平台分配限流器、重试队列与超时预算，避免一个平台的故障占满全部采集资源。以下为服务端实现。

### Codeforces

[实现与操作说明](codeforces.md)涵盖赛历、个人提交和榜单三类公开 API。教练核验账号归属后，仍然启用的绑定才能发起同步。所有 Codeforces 请求共享每进程 2.5 秒的最小间隔。100 个账号各取一页至少需要约 250 秒，分页与重试还需额外时间。

| 方法 | 使用方式 |
|---|---|
| `contest.list` | 用 `gym=false` 读取公开日程，在适配器中按时间范围和分区筛选 |
| `user.status` | 从最新一页开始按提交 ID 倒序分页，区分练习、虚拟、正式和非正式。保留返回的原始难度和标签。排除团队、管理者和幽灵记录 |
| `contest.standings` | 使用匿名 GET，仅传 `contestId`，在本地匹配正式个人参赛者。Gym 与自定义赛走授权文件 |

每轮读取到旧游标后再重叠一页。按平台和提交号幂等写入，整轮成功后才推进游标。每七天回查历史记录。缺失判题状态、测试中、只通过预测试时不计最终 AC。比赛结束且榜单解封后才提供终榜预览。

遇到限流或临时故障时退避重试。账号不存在或权限不足时由教练核查。重判可能增加或撤销 AC，实时查询按新事实重算。教练应复核受影响的任务和已发布考核，修订时保留原报告。

### 标准成绩导入

标准成绩表供教练补录历史数据或缺失场次，统一由服务端校验。下面是**项目自定义列名**，不假设平台提供同名的导出功能。缺少逐题结果时只保留总榜，不能根据采集时间推断首次通过时间。

| 导入类型 | 标准列 | 用途 |
|---|---|---|
| `results` | `entry_key,member_code,rank_no,solved,score,penalty_minutes` | 一行一名参赛者。须匹配本场唯一在册队员，首版工作台只支持个人赛 |
| `cells` | `entry_key,label,outcome,score,wrong_before_ac,first_ac_seconds` | 一行一个场内题目结果。先建题目表，未知项留空，明确未尝试才写 untried |
| `tasks` | `task_id,member_code,decision,evidence_ref` | 一行一个已布置的任务。只有可核实的按期完成证据才允许写 on_time |

预览时校验 UTF-8、表头、大小、行数、枚举、重复键和账号映射。文件限定为 CSV，上限为 5 MiB、2 万行。拒绝未经授权的来源、混合赛制和跨成员任务。不保存平台原文件，不执行单元格公式。参考 [OWASP 文件上传指引](https://cheatsheetseries.owasp.org/cheatsheets/File_Upload_Cheat_Sheet.html)。

`source_batch.scope_key` 包含数据类型和场次或任务范围。预览标识结合规范化内容、解析规则与映射版本。ETag 再纳入目标数据版本。确认时锁住该范围并重新校验。若已确认，直接返回原批次。若预览后目标已变化，返回 412 重新预览。更正已有成绩需要明确展示变更和理由。文件中没有出现的成员不做删除或补零。提交后清空暂存行。

### 后台任务

作业队列处理 `sync_account` 和 `refresh_contest`。赛程发现和自动拉榜另用 `contest_feed` 与 `contest_automation` 记录最近成功时间、租约或尝试时间。唯一键使用对象加调度时间槽或输入版本。短事务以 [`FOR UPDATE SKIP LOCKED`](https://www.postgresql.org/docs/current/sql-select.html) 领取任务，递增 attempts 并设置租约，立即提交。远端请求在事务之外。超时回收并重试。写结果时核对当前租约和 attempts，防止过期执行者晚写。用完重试次数的任务进入失败列表。多个进程部署时仍只保留一个 CF 采集执行者，或共用全局限流。

## 5. 权限、部署与验收

| 角色 | 允许 | 默认限制 |
|---|---|---|
| 队员 | 本人的绑定、报告、小结、更正申请 | 无法查询他人训练明细和选拔草稿，无法审核自己的证据 |
| 教练 | 核验队员、管理训练赛、复核、选拔、发布 | 变更成绩和名单均留审计，导入只限有权限的场次 |
| 系统管理员 | 账号管理、查询作业状态 | 不自动取得教练的发布和成绩修改权限 |

采用本地队内编号与密码，从工作台创建账号或重置密码后强制改密。命令行创建账号可通过 `-require-change` 要求首次改密，`reset-password` 会吊销目标账号会话并强制改密。口令使用 Argon2id 和独立随机盐。同源会话使用 HttpOnly Cookie，写请求校验 CSRF 令牌与请求来源。归档成员时撤销会话并停用平台绑定，恢复成员后需重新申请并核验平台账号。应用日志不记录密码或平台响应正文。参见 [OWASP 授权指引](https://cheatsheetseries.owasp.org/cheatsheets/Authorization_Cheat_Sheet.html)和[口令存储指引](https://cheatsheetseries.owasp.org/cheatsheets/Password_Storage_Cheat_Sheet.html)。

[Compose 部署](deployment.md)包含 Go 应用和 PostgreSQL，同机反向代理负责 HTTPS。数据库使用持久卷，定时异机备份并演练恢复。监控账号最近成功时间、同步延迟、队列中最老任务、未匹配行数与 API 响应时间。出现可测的读写竞争后再考虑独立部署 Worker。

**批量操作。** [批量入队](../server/internal/identity/roster.go)只创建普通队员。预览令牌与操作者、规范化名册和冲突情况绑定。确认时先生成独立初始口令和摘要，再用事务重新核对并创建名册和待核验账号。初始口令仅在成功响应中返回一次，过期预览和重复确认都无法再次读取。丢失响应后请核对名册，按需重置个别账号。

[批量周报](../server/internal/reports/batch.go)与单人发布复用证据检查和快照写入。按相同成员顺序落库，避免两个交叉批次相互等待。成功的请求留存报告编号与版本回执，重复确认可取回原回执。预览后若结果或证据发生变化，需重新预览。页面只显示当前用户有权访问的内容。

**上线验收重点**

- 先对照[选拔算例](evaluation.md)复核统计结果，再让 Go 集成测试覆盖外部失败、分页插入、重复确认、过期租约、越权和版本冲突。
- 前端用同一批样例核对 0、无样本、待核、同步延迟、未解封五种状态。用两名不同队员验证对方明细不可访问。
- 用牛客和 VJudge 各一场有权使用的成绩试映射，核对逐题完整度和截止时间含义。洛谷按普通账号实测可用范围。验证平台凭证只存在于服务端，任务失效不影响历史查询。
- 选拔前核对候选人和赛程，赛后人工复算一组并列名次、一个缺场案例、一次重判，确认快照可还原后再发布。
