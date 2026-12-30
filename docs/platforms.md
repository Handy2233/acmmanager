# 接入一个新的 OJ

每个 OJ 提供一个 [Go 适配器](../server/internal/platform/adapter.go)。应用启动时用 [platform.New](../server/internal/platform/registry.go) 注册已启用的模块。适配器负责理解平台的账号、分页、判题状态和赛制。导入模块匹配队员并核对批次，训练模块保存已确认的事实，评估模块只读取标准数据。

第一版采用编译时集成、启动时注册。接入新的 API 需要构建并部署一次 Go 服务。只要新平台能转换为现有的个人提交、成绩表或任务结果，前端页面、评估公式和表结构均可复用。

## 1. 按已有数据选择要实现的能力

| 适配器字段 | 目录接口字段 | 约定 |
|---|---|---|
| `NormalizeAccount` | `bindAccount` | 规范化账号键。账号是否存在及是否属于申请人需要另行核验 |
| `FetchSubmissions` | `syncSubmissions` | 输入已核验个人账号和游标，返回个人提交页。必须同时提供账号规范化 |
| `FetchPractice` | `syncPractice` | 已核验账号的练习汇总。与逐条提交同步分开，当前每个平台只使用一种账号调度模式 |
| `FetchPracticeAs` | `collectorPractice` | 在普通账号授权范围内核对练习汇总，需同时配置 `FetchPractice` |
| `DiscoverContests` | `discoverContests` | 输入起止时间，返回窗口内开赛的公开赛事。只包含比赛编号、标题、系列、赛制与起止时间 |
| `FetchStandings` | `syncStandings` | 输入平台比赛编号，返回含终榜状态的场次结果。可独立于个人账号同步 |
| `FetchStandingsAs` | `collectorStandings` | 使用一份授权读取个人榜单，同时需要 `NormalizeAccount` 和 `FetchStandings` |
| `ValidSession` | 随榜单或练习汇总授权采集使用 | 可选的离线格式检查，安装前调用，不访问外站 |
| `DescribeContest` | 随 `syncStandings` 使用 | 可选的轻量赛程查询。未配置时从榜单中取元数据，接口只返回赛程与题目，剔除参赛者 |
| `ImportKinds` | `importKinds` | 允许使用的队内标准 CSV 模板。`results` 为总榜，`cells` 为逐题结果，`tasks` 为任务凭证 |

每个字段都可独立选配，只需要满足上表中的依赖。未实现的回调留空，目录会关闭对应入口。标准 CSV 的列定义见[接入与导入设计](engineering.md#标准成绩导入)。拿到某个平台的授权原始格式后，可以在该平台的适配包内增加转换逻辑。

外部采集统一在 Go 服务端执行，调度器按平台和任务类型选择已注册的回调。账号绑定、远程同步和文件补录是独立能力，支持 CSV 不代表可以远程拉取。见[服务端集中采集](collection.md)。

### 示例 A · 只导入校内 OJ 总榜

下面是应用启动时的装配片段。校内 OJ 可以只有一个能力，完全不依赖远程 API。

```go
modules := append(adapters.Modules(config), platform.Adapter{
    Code: "campus_oj",
    Name: "校内 OJ",
    ImportKinds: []platform.ImportKind{platform.Results},
})
registry, err := platform.New(modules...)
if err != nil {
    return err
}
httpapi.RegisterPlatforms(authenticatedMux, registry)
```

该模块允许导入总榜，个人账号绑定、个人提交同步和远程榜单同步均关闭。Go 侧用 `registry.CheckImport("campus_oj", platform.Results)` 校验类型。角色权限、文件内容和场次归属由业务层继续检查。

### 示例 B · 开通个人提交接口后

在 `server/internal/adapters/campus/` 建立客户端，把上面的校内模块替换成以下定义。两种配置使用同一个稳定编码，不能同时注册。`client` 由该平台的包实现，回调签名见[适配器定义](../server/internal/platform/adapter.go)。

```go
campus := platform.Adapter{
    Code: "campus_oj",
    Name: "校内 OJ",
    NormalizeAccount: client.NormalizeAccount,
    FetchSubmissions: client.FetchSubmissions,
    ImportKinds: []platform.ImportKind{platform.Results},
}
```

客户端在自己的包内处理 URL、认证、返回字段、游标和重判。每页返回 `SubmissionPage`，中间页带 `NextPage`，最后一页带 `Checkpoint`。游标只存位置，不含鉴权信息。Worker 逐页幂等入库，全部成功后才推进持久游标。相同平台不同账号不得共享游标。遇到限流按平台退避，停止该平台的新任务时保留上次成功范围。

个人提交和手动榜单在请求期间由[调度器续租](../server/internal/syncer/lease.go)。适配器需将收到的 `ctx` 传递给每次网络请求，分页和限流等待也应在取消时及时退出。外部请求期间不持有数据库事务，适配器不自行写入任务表或平台成绩。接入后可通过[同步状态接口](collection.md#查看同步状态)核验能力、周期、历史覆盖与作业积压情况。

### 示例 C · 添加公开赛程

若平台有合适的公开赛程，注册 `DiscoverContests`，需要赛后自动获取榜单时再提供 `FetchStandings` 与账号匹配。两个方法使用同一客户端的限流预算。服务端每个平台运行独立的[日程与榜单任务](../server/internal/syncer/feeds.go)，账号同步、手动榜单使用原来的作业队列。

```go
campus.DiscoverContests = client.DiscoverContests
campus.FetchStandings = client.Standings
```

赛程方法遵守 `[from, until)` 开赛时间窗口。返回 `[]platform.ScheduledContest`，按平台比赛 ID `ExternalKey` 去重。标题 `Title` 相同的不同场次保留。系列名 `Series`、赛制 `Ruleset`、开赛和结束时间 `StartsAt` 与 `EndsAt` 分别填写。使用平台稳定身份匹配队员。可参考[牛客系列赛](../server/internal/adapters/nowcoder/discovery.go)和 [Codeforces Div](../server/internal/adapters/codeforces/discovery.go)。

日程自动写入 `contest` 并建立 `contest_automation` 记录。仅对存在在队已核验账号的平台自动获取近期已结束的榜单，[CacheStandings](../server/internal/contests/collection.go) 缓存时丢弃无关选手。教练按需单独设置应到名单、确认成绩及定榜。手工创建、取消或已定榜的场次不会被自动任务修改。调度关系与访问权限见[集中采集说明](collection.md)。

### 示例 D · 接入组长授权

只在平台支持授权读取且能够核对登录身份时提供 `FetchStandingsAs`。同一平台实例可被并发调用。参考[牛客会话校验](../server/internal/adapters/nowcoder/session.go)和[分页逻辑](../server/internal/adapters/nowcoder/standings.go)。

- 使用 `platform.Access` 中的 `ExternalKey`、`Session` 和 `Check`。会话仅用于这次请求，禁止保存在共享客户端或任务参数里。每一页等待限流后先调用 `Check(ctx)`，该函数返回错误时立即停止，再次访问时重新读取授权。
- 每一页核实当前登录身份与预期账号一致。未登录、身份变化、仅部分可见时分别报告状态。客户端不可转发原始异常、头部或平台响应。不同来源共用同一平台的速率与退避策略。
- 仅在平台提供可信的整榜版本时填写 `Standings.UpdatedAt`。未知时保留零值。分别使用 `Subset` 标记筛选范围、`Limited` 标记截断等限制。个人提交时间、比赛结束时间和 HTTP 响应时间均不能代替榜单版本。
- [授权服务](../server/internal/collectors)负责核对名册与授权生命周期。[合并模块](../server/internal/consensus)以独立组长为单位核对最新版本与内容一致性。平台适配器只交付标准榜单，成绩确认仍归训练赛模块处理。

## 2. 前后端和存储边界

```mermaid
flowchart LR
    Vue[Vue 账号与导入页面] -->|GET /platforms| API[Go HTTP API]
    API --> Registry[只读注册表]
    API -->|请求同步| Worker[Go 后台任务]
    Worker --> Registry
    Registry --> C[赛事日程适配器]
    C --> Calendar[赛程与待核榜单]
    Calendar -->|教练核验| Ingest
    Registry --> A[提交适配器]
    Registry --> B[榜单适配器]
    A --> Ingest[服务端校验与写入]
    B --> Access[核验来源和榜单版本]
    Access --> Ingest
    API -->|教练补录| Ingest
    Ingest --> DB[(PostgreSQL)]
    DB --> Metrics[成长 / 考核 / 选拔]
```

- **初始化**。应用在启动配置中选择模块，构造一次注册表，HTTP 和 Worker 使用一致的配置。编码规则为 `^[a-z][a-z0-9_]{0,31}$`，重复或非法注册会报错。新平台接入后执行 `acm migrate`，按 `registry.List()` 更新数据库目录。停用平台时从启用列表移除，保留历史行，编码不可复用于其他平台。
- **Vue**。通过 [GET /api/v1/platforms](../api/openapi.yaml) 读取目录。账号选择器取 `bindAccount` 为真的平台，手动同步按钮检查 `syncSubmissions`。自动赛程按 `discoverContests` 展示，教练可通过 `GET /api/v1/contest-feeds` 查看最近一次检查和上次成功时间。教练导入页按 `importKinds` 列出模板。查询历史数据时，即使原平台停用也显示原平台名或编码。
- **服务端**。从已核验账号或场次记录确定平台。创建任务、执行任务、预览与确认时都要核对对应能力。未启用或未注册的模块返回 `422 PLATFORM_UNAVAILABLE`，不支持的操作返回 `422 CAPABILITY_UNSUPPORTED`。账号归属和角色权限单独校验。客户端不能指定任意请求 URL。
- **数据**。`oj_platform` 保留稳定编码和显示名。`source_batch.platform` 记录数据所属平台，`channel` 区分 `api`、`file`、`manual`。文件上传由服务端确定为 `file`。同一平台可以同时提供文件和 API。账号、题号、提交号及批次按平台隔离。队内场次使用 `local`。手工录入外站比赛时仍填写原比赛平台，渠道为 `manual`。
- **评估**。只读取规范化后的事实。没有稳定题号的记录先待核。没有逐题成绩的总榜可以用于同场排名，不能推断专题通过率。若要增加全新数据类型，例如代码评审记录，需要单独扩展数据契约、存储和指标。

```sql
INSERT INTO oj_platform (code, display_name) VALUES ($1, $2)
ON CONFLICT (code) DO UPDATE SET display_name = excluded.display_name;
```

## 3. 版本与验证

[OpenAPI](../api/openapi.yaml) 描述全部在线入口。正式启动时通过 [adapters.Modules](../server/internal/adapters/defaults.go) 加载配置。`adapters.Defaults()` 仅保留账号规范化与文件导入，用于无需远端访问的场合。开启与关闭每个来源的远程能力后，都要分别检查平台目录和相应按钮。

- 在 `server/` 运行 `go build ./...`。在独立数据库按 [README](../README.md) 初始化服务，验证不同平台可以复用外部标识，且账号与批次不能跨平台混用。
- 远程榜单中的 `Final` 表示终测和解封状态。`Limited` 标识不完整的可见范围，`Subset` 表示主动选择了部分人群。两者不能作为全量榜单核对未命中记录。通过 `Notice` 解释适用范围，禁止把原始响应或凭证放进提示。
- 新客户端须把请求上下文传给外部调用。使用稳定、无敏感字段的错误摘要，可通过 `SyncFailure() (message string, retry bool)` 声明重试策略。参考 [Codeforces](../server/internal/adapters/codeforces/client.go) 与 [牛客](../server/internal/adapters/nowcoder/client.go)。
