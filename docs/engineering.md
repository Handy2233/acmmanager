# 前后端实施设计

## 1. 运行边界

**模块独立开发，应用统一运行。** Go 后端按业务分包，HTTP 和后台任务都是应用入口。普通调用直接使用 Go 函数，外部依赖由调用方声明小接口或函数参数。应用启动时集中装配。首版不需要为每个模块配置服务地址、独立进程、消息队列或文件管道。

| 模块 | 对外提供 | 负责写入 | 约束 |
|---|---|---|---|
| 身份与名册 | 已核验的账号映射、角色判断 | 队员与账号 | 不读平台页面，不判断成绩 |
| 平台接入 | 单个 OJ 的标准提交页、榜单 | 无业务表写权限 | 返回数据和错误，不依赖评价规则 |
| 导入 | 批次校验、名册匹配、成绩预览 | 导入批次与暂存数据 | 确认前不改变正式成绩 |
| 训练 | 场次、参赛成绩、点名与任务 | 训练事实 | 通过本模块的操作更正事实并留审计 |
| 评估 | 成长、考核与选拔结果 | 版本化报告快照 | 只读已确认事实，不访问 OJ，不修改原始成绩 |
| 调度 | 领取、重试和结束任务 | 后台作业 | 按来源限制并发，每个任务独立提交或失败 |

共享一个 PostgreSQL 实例。表的写入由所属模块负责，跨模块查询使用稳定的读模型。需要原子提交时，由应用层编排同一事务内的模块操作。Vue 按训练、成长、考核、选拔划分页面和请求，各页面只依赖公开 API，避免把所有状态放进同一个全局对象。

### 已实现的协作示例

[PrepareStandings](../server/internal/ingestion/standings.go) 接收榜单快照和队员查找函数。它一次读取输入，依次匹配名册、去重和校验，返回结构化的单场预览。名册可以来自 [ReadRoster](../server/internal/ingestion/roster.go)，也可以由应用预先从数据库加载并提供查询函数。后续训练模块可直接使用预览中的行。需要导出时才调用 `WriteCSV`。

```go
preview, err := ingestion.PrepareStandings(input, members, ingestion.Options{})
if err != nil {
    return err
}
// 调用方核对 preview.Platform、preview.Contest 和目标场次，再展示 preview.Rows。
```

外部采集走[服务端集中采集流程](collection.md)。后台任务调用平台注册表，前端只请求校队服务。以上函数负责已有 JSONL 个人榜单的预览，命令行工具可用于核对历史批次。远程适配器直接返回 Go 结构体，在线服务不依赖这些工具。

### 教练补录历史成绩的目标流程

```mermaid
sequenceDiagram
    actor Coach as 教练
    participant Vue as Vue 导入页
    participant API as Go API
    participant I as 导入模块
    participant T as 训练模块
    participant DB as PostgreSQL
    participant W as 后台任务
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
    T->>DB: 同一事务写入赛果、审计和重算任务
    API-->>Vue: 返回已确认批次
    W->>DB: 领取任务，核对受影响的任务与证据
    Vue->>API: 重新查询成长、考核或选拔
    API->>DB: 读取视图、待核项和最近一次成功时间
    API-->>Vue: 数值、样本量、来源和缺失原因
```

### 建议的代码目录

以下为开发阶段的目录约定。当前已实现平台注册与目录、个人榜单预览和 Go 命令行入口。

```text
api/openapi.yaml              HTTP 契约
db/                           基线 DDL 与读模型
server/
  cmd/acm/                    计划装配 Go 应用，启动 API 与后台任务
  cmd/acm-roster/             可选的名册匹配入口
  cmd/acm-dedupe/             可选的去重入口
  cmd/acm-results/            可选的 CSV 导出入口
  internal/
    snapshot/                 共享 JSONL 记录契约
    identity/                 校内身份、队员、账号核验与权限
    platform/                 平台能力、标准数据类型和只读注册表
    adapters/                 默认模块和平台专属实现
      codeforces/             计划接入的公开 API 客户端和响应映射
    ingestion/                名册匹配、去重、预览和格式转换
      sheets/                 所有平台共用的队内标准模板
    training/                 题目映射、场次、终榜、出勤、任务和小结
    evaluation/               成长、考核、选拔、快照与修订
    jobs/                     调度、租约、失败重试
    httpapi/                  生成的接口类型、路由和错误映射
    store/                    pgx 连接池、SQL 查询及事务
web/
  src/
    api/                      生成的 OpenAPI 类型与 fetch 封装
    features/                 growth、assessment、selection、training、imports
    components/               指标、来源提示、证据抽屉、空状态
    router/                   登录态与页面入口
```

### 故障影响范围

平台回调返回错误时丢弃本次不完整数据。[注册表](../server/internal/platform/registry.go)在调用边界捕获同一 goroutine 内的适配器 panic，并将其转成带平台与操作名的错误。已取消的请求不会启动采集，取消后迟到的结果也不会用于推进游标。每个导入批次使用自己的[去重状态](../server/internal/ingestion/dedupe.go)，冲突不会留下半份预览。

进程内模块仍共享内存与数据库。超时依赖客户端遵守 context，注册表无法中断忽略取消信号的代码，也无法隔离进程崩溃。后续给各平台设置独立的时间和并发上限。若后台采集持续占用内存或影响 API 可用性，可将采集任务单独部署为服务端 Worker。

## 2. Vue 信息架构

建议以 [Vue 3 + TypeScript + Vite](https://vuejs.org/guide/typescript/overview.html) 单页应用起步。工作台进入后按角色选择默认页面。图表按路由加载。手机优先保证查看个人周报、记录卡点和申请更正，教练端批量操作以桌面为主。

| 路由 | 首屏 | 主要交互 |
|---|---|---|
| `/me`、`/members/:id/growth` | 下个到期任务、活跃日历、专题表现和来源覆盖 | 切换完整周或 28 天，展开每道题和复盘，记录训练小结 |
| `/members/:id/assessment` | 出勤、到期任务、已豁免、待核 | 查看场次、截止时间和凭证，提交更正理由 |
| `/training/:id` | 应到名册、点名、个人榜、单题结果 | 按队内编号匹配，核实请假，指定补题和截止日 |
| `/selections/:id` | 指定场次、可比人数、缺场列表、逐场分数 | 勾选三人查看重叠题和独有题，登记试训与选择理由 |
| `/imports` | 来源状态、导入历史、失败原因 | 选择场次及数据类型、预览差异、纠错后确认 |
| `/settings/accounts` | 平台账号、核验状态和最后同步 | 申请绑定、暂停同步、请求重新核验 |

- 使用 Vue Router 保存时间区间和筛选条件，TanStack Query for Vue 管理请求、缓存和失效。数据键包括当前登录主体、队员、区间、规则版本。登出清空缓存。首版只把会话和跨页的未提交编辑放入共享状态。
- Element Plus 负责表格、表单和导入步骤。ECharts 展示本人的时间序列和专题矩阵。多平台难度分开显示。指标旁保留分子、分母、最近同步时间。未知显示“待核”，无任务显示“无样本”，已核实的零显示数字 0。
- 使用 `openapi-typescript` 生成类型，集中处理超时、会话过期、权限错误和请求编号。Go 侧可用 `oapi-codegen` 生成类型及接口。编译检查契约，公式只保留在后端。导入完成后刷新涉及的场次、成员及选拔，后台任务尚未完成时标注“更新中”。

## 3. 数据模型和写入原则

[基线 SQL](../db/schema.sql) 使用单校名册。`member` 表示个人，`team_roster` 表示某场临时组队。成员换组或转年级不会改写过往阵容。若将来服务多所学校，必须在开放第二所学校前增加租户边界、联合唯一约束和跨校访问测试。

| 数据域 | 核心关系 | 约束 |
|---|---|---|
| 账号 | `member → oj_account → submission` | 一个活跃平台身份只能归一人。CF handle 统一大小写。更名需复核，保留历史映射和变更记录 |
| 题目 | `problem_ref → problem ← contest_problem` | 平台题号和场内题号分开。CF 用题集命名空间、contestId 和 index，缺少稳定题号进入待核 |
| 比赛 | `contest → result → result_cell` | 个人每场至多一条结果。团队结果的 member_id 必须为空，成员在 team_roster。只有总榜时不填单题 |
| 训练 | `attendance`、`task`、`training_log` | 排期时冻结应到名册。每人每题每次布置一行。补题关联原场次和题目 |
| 选拔 | `selection → selection_member / selection_round` | 固定候选人和场次。数据库禁止团队赛，应用拒绝虚拟赛和重复使用同一场 |
| 来源与修订 | `source_batch`、`audit_event`、`job`、`report_snapshot` | 事实可更正，审计和正式快照只追加。批次限定来源、业务范围和内容版本 |

**查询和发布。** [统计 SQL](../db/metrics.sql) 中，`practice_day` 和 `first_observed_solve` 用于个人成长，`solo_topic_opportunity` 用于逐题证据，`assessment_counts` 返回到期计数，`selection_summary` 比较同场有效记录，`lineup_coverage` 对三人逐题计算覆盖。题单核对完整后才设置 `problem_list_verified`。题单不全的场次仍可用于有正式名次的选拔。

日常查询直接读视图。发布时采用同一事务的一致性快照，固化最小证据、映射、人数、缺失项、规则参数和输出结果。历史查看直接返回发布值。变更后重新复核发布，保留旧版。

**写入幂等。** 同步依靠平台和外部提交 ID，批量成绩依靠场次和参赛单位，补题依靠人、场次和题号。禁止按姓名、题目标题或同一天进行模糊去重。在同一事务中写事实、审计和待重算任务，避免入库后漏算。线上数据库角色只给审计表和快照表追加与必要的查询权限。

## 4. 平台适配与调度

遵循[平台接入规范](platforms.md)。每个适配器只实现有条件支持的能力。前端从平台目录读取能力，服务端对所有请求和任务再次校验。按平台分配限流器、重试队列与超时预算，避免一个平台的故障占满全部采集资源。以下为首版接入计划。

### Codeforces

仅给经过核验、同意同步且仍启用的个人账号建任务。首版只接公开接口，由一个 Worker 负责对外请求。参考[官方频率说明](https://codeforces.com/apiHelp)、[方法列表](https://codeforces.com/apiHelp/methods)和[对象定义](https://codeforces.com/apiHelp/objects)。

| 方法 | 使用方式 |
|---|---|
| `user.info` | 检查 handle 是否存在。存在不等于本人拥有，仍需队内核验 |
| `user.status` | 以 `from=1` 开始按提交 ID 倒序分页。仅接收已匹配单人身份，区分练习、虚拟、正式和非正式。团队、管理者和幽灵记录排除 |
| `problemset.problems` | 按需更新原始难度和标签。保留未评级状态，不填 0 分 |
| `contest.standings` | 公开常规赛使用匿名 GET，仅传 `contestId`，按场次复用完整官方榜，在本地筛选队员并丢弃无关人员。Gym 和 mashup 另有授权要求，首版走授权文件 |
| `user.rating` | 可选扩展，另存平台内变化历史。首版核心指标不依赖 Rating |

**同步流程**

1. 初次回填按账号分批进行，记录连续覆盖范围。建议增量每 30 分钟一次并错开调度。官方上限为每两秒一次，首版所有 CF 作业共享 2.5 秒间隔。若 100 个账号各请求一页，理想条件约需 250 秒，另需给分页、补查和失败重试留余量。
2. 从最新一页开始，记住本轮最大提交 ID，向后读到旧游标并额外重叠一页。翻页时允许出现重复，逐页按外部 ID 幂等更新。完整成功后才前移游标。新增提交留给下轮。对重叠页、待判项和近期已结束场次再次核实。定期按账号轮流回查较老记录，支持指定历史区间重算。
3. HTTP 成功仍检查 JSON 的 `status`。遇到 `FAILED`、限流或临时故障，保留上次成功范围，退避重试并加入抖动。账号不存在或权限不足进入人工处理。缺失 verdict、测试中、仅通过样例或预测试或比赛仍封榜时不发布最终结论。比赛结束且榜单解封后再核实。
4. 重判可能增加或撤销 AC。重算涉及的“队员 × 统一题号”全部历史的首解、相关任务和受影响周次。对已发布考核和选拔发起复核，不能静默覆盖。适配器将个人提交转换为统一记录后写入 `submission`。榜单按 `result` 写。

### 标准成绩导入

标准成绩表供教练补录历史数据或缺失场次，统一由服务端校验。下面是**项目自定义列名**，不假设平台提供同名的导出功能。缺少逐题结果时只保留总榜，不能根据采集时间推断首次通过时间。

| 导入类型 | 标准列 | 用途 |
|---|---|---|
| `results` | `entry_key,member_code,rank_no,solved,score,penalty_minutes` | 一行一个参赛单位。个人须匹配唯一队员，团队只用队伍编号并另核对阵容 |
| `cells` | `entry_key,label,outcome,score,wrong_before_ac,first_ac_seconds` | 一行一个场内题目结果。先建题目表，未知项留空，明确未尝试才写 untried |
| `tasks` | `task_id,member_code,decision,evidence_ref` | 一行一个已布置的任务。只有可核实的按期完成证据才允许写 on_time |

预览时校验 UTF-8、表头、大小、行数、枚举、重复键和账号映射。文件限定为 CSV，例如 5 MiB、2 万行的可配上限。拒绝未经授权的来源、混合赛制和跨成员任务。不保存平台原文件，不执行单元格公式。参考 [OWASP 文件上传指引](https://cheatsheetseries.owasp.org/cheatsheets/File_Upload_Cheat_Sheet.html)。

`source_batch.scope_key` 包含数据类型和场次或任务范围。预览标识结合规范化内容、解析规则与映射版本。ETag 再纳入目标数据版本。确认时锁住该范围并重新校验。若已确认，直接返回原批次。若预览后目标已变化，返回 412 重新预览。更正已有成绩需要明确展示变更和理由。文件中没有出现的成员不做删除或补零。提交后清空暂存行，过期预览定时清理。

### 后台任务

任务类型可从 `sync_account`、`refresh_contest`、`reconcile_tasks`、`rebuild_report` 开始。唯一键使用对象加调度时间槽或输入版本。短事务以 [`FOR UPDATE SKIP LOCKED`](https://www.postgresql.org/docs/current/sql-select.html) 领取任务，递增 attempts 并设置租约，立即提交。远端请求在事务之外。超时回收并重试。写结果时核对当前租约和 attempts，防止过期执行者晚写。用完重试次数的任务进入失败列表。多个进程部署时仍只保留一个 CF 采集执行者，或共用全局限流。

## 5. 权限、部署与验收

| 角色 | 允许 | 默认限制 |
|---|---|---|
| 队员 | 本人的绑定、报告、小结、更正申请 | 无法查询他人训练明细和选拔草稿，无法审核自己的证据 |
| 教练 | 核验队员、管理训练赛、复核、选拔、发布 | 变更成绩和名单均留审计，导入只限有权限的场次 |
| 系统管理员 | 账号管理、作业状态、故障重试、备份 | 不自动取得教练的发布和成绩修改权限 |

优先接入学校已有的统一身份认证。若不可用，可采用邀请注册。设计采用同源安全会话 Cookie、写请求的 CSRF 校验。每次请求校验角色及目标记录归属，包含批量、导出和后台作业。账号解绑停止同步，按学校留存要求处理历史与备份。日志仅保留请求编号、对象编号和错误摘要。[OWASP 授权指引](https://cheatsheetseries.owasp.org/cheatsheets/Authorization_Cheat_Sheet.html)

初期用 Docker Compose 管理反向代理、Go 应用和 PostgreSQL，仅开放 HTTPS。数据库使用持久卷，定时异机备份并演练恢复。监控账号最近成功时间、同步延迟、队列中最老任务、未匹配行数与 API 响应时间。同步故障只影响新鲜度，页面保留历史结果。出现可测的读写竞争后先分开 API 与 Worker。聚合查询成为瓶颈时，再加按日汇总或物化视图。

**上线验收重点**

- 先对照[选拔算例](evaluation.md)复核统计结果，再让 Go 集成测试覆盖外部失败、分页插入、重复确认、过期租约、越权和版本冲突。
- 前端用同一批样例核对 0、无样本、待核、同步延迟、未解封五种状态。用两名不同队员验证对方明细不可访问。
- 用牛客和 VJudge 各一场有权使用的成绩试映射，核对逐题完整度和截止时间含义。洛谷按普通账号实测可用范围。验证平台凭证只存在于服务端，任务失效不影响历史查询。
- 选拔前核对候选人和赛程，赛后人工复算一组并列名次、一个缺场案例、一次重判，确认快照可还原后再发布。
