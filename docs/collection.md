# 服务端集中采集

所有 OJ 请求由 Go 后端发起。教练在工作台选择场次，队员登记自己的平台标识。前端只与校队 API 通信，负责展示同步状态、查看成绩和处理待核项。

## 当前实现与后续工作

- **已经实现**。[平台注册表](../server/internal/platform/registry.go)提供能力发现与调用分发，支持取消请求、错误隔离和空能力检查。[导入模块](../server/internal/ingestion/standings.go)可以读取标准个人榜单记录并生成预览。
- **尚待实现**。真实 OJ 客户端、服务端凭证加载、后台调度、同步结果入库和教练确认流程。[默认平台](../server/internal/adapters/defaults.go)没有配置远程回调。`GET /api/v1/platforms` 只按实际注册的能力提供同步选项。

## 目标流程

1. 服务端定时创建任务，也接受已授权用户从工作台发起的同步请求。请求只携带队内账号或场次 ID。后端查出对应的平台、外部标识和权限，拒绝任意来源网址。
2. Worker 按任务类型调用 `Registry.Submissions` 或 `Registry.Standings`。个人记录按账号增量获取，比赛按场次获取一次并匹配本队成员。同一轮调度内重复请求复用任务。
3. 适配器负责平台认证、分页和字段转换，返回 [SubmissionPage 或 Standings](../server/internal/platform/adapter.go)。单人和团队成绩分开，封榜或仍在重判的成绩暂不用于正式评价。
4. 服务端按平台和外部账号关联队员，核对题号、参赛形式、场次与来源。冲突记录进入待核列表。确认后在同一事务中写入成绩、批次、审计和重算任务。增量任务在整轮成功后才推进游标。
5. 工作台显示最近成功时间、覆盖范围与异常原因。评估模块从数据库读取已确认的事实，查看报告不会触发对外请求。

## 平台分工

| 来源 | 服务端负责的范围 | 数据不足时的处理 |
|---|---|---|
| 牛客 | 周赛、月赛、练习赛和挑战赛按系列与场次组织。核实专用账号可用的授权来源，赛后获取终榜并按 UID 匹配 | 未接通时由教练补录有权使用的成绩。只有总榜时不生成逐题数据 |
| Codeforces | 使用[官方 API](https://codeforces.com/apiHelp/methods)同步个人提交及公开常规赛榜单，区分 Div 和参赛方式 | 限流时延后重试，未出现在正式榜单不代表缺勤 |
| VJudge | 自办考核按比赛编号与组织者权限核实解封后的成绩，保留场内题号和原题映射 | 远程数据不可用时由组织者核对补录，团队结果不分摊到个人 |
| 洛谷 | 使用普通账号验证可用的授权赛果来源，日常任务由队内题单管理，无需高级团队 | 遵守[平台提交记录规则](https://www.luogu.com.cn/discuss/1368593)。无法核实通过时间的项目保持待核 |

## 账号与运行维护

- 采集账号仅用于服务端访问。队员身份由已核验的平台账号映射确定。每个平台分别管理凭证和会话，配置放在部署环境的密钥存储中。凭证不得进入代码库、前端响应、任务载荷、数据文件或日志。
- 每个平台独立设置限流、超时与重试。凭证过期或权限不足时暂停对应来源并提示管理员。保留上次成功的数据，其他来源继续运行。
- [标准成绩表](engineering.md#标准成绩导入)只用于补录和更正，走相同的服务端核验与审计流程。它不会打开平台的远程同步能力。

## 维护现有个人榜单

Go 命令仅处理已经取得的历史数据，不向 OJ 发起请求。运行 `make` 后可在 `dist/bin/` 找到三个可选工具。名册为 UTF-8 CSV，表头为 `platform,uid,member_code`。

[JSONL v1](../server/internal/snapshot/jsonl.go) 每行一条个人比赛成绩。`at` 为观察时间，`uid` 为参赛者的平台账号标识。以下为模拟数据。

```json
{"v":1,"kind":"standing","platform":"nowcoder","contest":"321","uid":"123","at":"2026-06-01T10:00:00Z","rank":"2","solved":"1","score":null,"penalty":"01:15:00"}
```

```bash
set -o pipefail
export PATH="$PWD/dist/bin:$PATH"
mkdir -p tmp outputs
acm-roster captures/roster.csv < captures/standings.jsonl \
  | acm-dedupe \
  | acm-results > tmp/results.tmp && mv tmp/results.tmp outputs/results.csv
```

- [acm-roster](../server/cmd/acm-roster/main.go) 按平台与账号匹配队员，保留匹配行。
- [acm-dedupe](../server/cmd/acm-dedupe/main.go) 按平台、比赛与账号合并重复观测。除观察时间外存在差异时，停止输出并提示核对。
- [acm-results](../server/cmd/acm-results/main.go) 将单场已关联名册的记录转为总榜 CSV。缺失分数或通过数留空。仅当确认裸数罚时单位为分钟时才使用 `-penalty-minutes`。
