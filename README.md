# ACM Manager

面向单校 ACM 队的训练管理与评估系统。教练组织个人赛、核对成绩、安排补题并发布报告。队员查看自己的比赛与训练记录，提交完成凭证或申请更正。个人成长、出勤考核与选拔试算分别展示。

**当前为可试用版本。** Go 服务负责身份认证、平台接入、后台任务和 API，并同源托管 Vue 3 工作台。PostgreSQL 保存已核实的训练事实和历史报告。由校队负责人核对真实名单、赛果及本校规则后，再用于实际考核。

## 快速开始

正式部署可按[Docker Compose 部署、备份和恢复手册](docs/deployment.md)操作。下面是独立开发机的最小启动流程，需要 Go 1.26、Node.js 24 与 npm、PostgreSQL 18、Make 和 Bash。数据库角色需要具备在目标库创建表、视图和函数的权限。

```bash
# 在仓库根目录执行，使用新的空数据库
make
createdb acm_manager
export DATABASE_URL="postgres:///acm_manager?host=/var/run/postgresql&sslmode=disable"
dist/bin/acm migrate

# 为本机创建第一名教练，密码 10 至 72 字节
read -r -s -p '教练初始密码 ' ACM_INITIAL_PASSWORD
printf '\n'
ACM_INITIAL_PASSWORD="$ACM_INITIAL_PASSWORD" dist/bin/acm create-user \
  -code COACH01 -name '校队教练' -role coach
unset ACM_INITIAL_PASSWORD

# 仅供本机 HTTP 访问。生产环境使用 HTTPS 和安全 Cookie
ACM_SECURE_COOKIE=false dist/bin/acm serve
```

打开 [http://127.0.0.1:8080](http://127.0.0.1:8080)，用刚创建的账号登录。数据库连接可按实际环境改成 TCP 或其他 Unix 套接字路径。应用没有预置密码或演示账号。初次部署及升级先执行 `migrate`，请勿在已有数据库重复手工加载基线文件。

| 场景 | 操作 |
|---|---|
| 独立构建 | `make tools` 构建 Go 应用与工具，`make web` 构建 Vue 静态站点 |
| 前端开发 | 保持默认端口的 Go 服务运行，在 `web/` 执行 `npm run dev`。Vite 转发 `/api/v1` |
| 服务检查 | `GET /healthz` 检查数据库连通性，`GET /api/v1/session` 查询当前登录状态 |
| 初始系统管理员 | 另行使用 `create-user -role admin` 创建。管理员维护账号，教练负责成绩和考核 |

## 完成第一场训练赛

1. **建立名册。** 教练在成员管理页添加队员。队员首次登录修改密码，申请绑定平台账号，教练核验归属。学校名称只辅助筛选。
2. **建赛。** 进入训练赛，选择平台、起止时间、赛制、应到名单和题单。牛客与 Codeforces 可以粘贴比赛主页链接或填写编号，从服务端读取赛程和题目，核对后创建。客户端只向校队服务发送编号。
3. **确认成绩。** 赛后选择同步榜单或按页面模板导入 CSV。核对新增、变更与异常行，更正原有成绩时填写原因。点名单独操作，不能因榜单缺人判为缺席。
4. **定榜与补题。** 确认终测完成、榜单解封后，在比赛状态中确认终榜。逐题题单完整时再勾选题单核验。可为未通过的成员布置补题，审核完成凭证。
5. **复盘与发布。** 在训练评估中查看日期区间、样本量和待核项。已发布报告保留原始版本。选拔组队按共同个人赛试算，勾选三人查看题目覆盖。

## 数据来源

| 来源 | 当前支持 | 注意事项 |
|---|---|---|
| 牛客 | 服务器读取比赛信息和赛时总榜，支持学校条件及总榜、逐题导入 | 正式参赛和打星选手合并，排除赛后练习。部分分不算通过。匿名返回可能不全 |
| Codeforces | 个人提交增量同步、重判回查、公开常规赛终榜、成绩表导入 | 仅使用公开 API 可见范围。比赛榜单与个人练习分开 |
| VJudge | 自办考核按组织者核实的总榜与单题模板导入 | 不假定所有场次均支持远程读取 |
| 洛谷 | 普通 UID 绑定、队内题单、训练小结复核、个人赛总榜导入 | 无需高级团队，不自动获取个人提交历史 |
| 队内 | 点名、请假、题目分层、任务、凭证与更正 | 待核或没有样本时，正式比率留空 |

服务端按平台隔离任务与凭证。前端读取 `GET /api/v1/platforms` 决定显示哪些操作。关闭某个来源的远程同步后仍可查询历史数据。教练可使用有权使用的文件补录缺失记录。

![ACM 校队训练系统模块架构](docs/architecture.svg)

## 开发与运营资料

- [工程结构与模块边界](docs/engineering.md)及[OpenAPI 0.3.0](api/openapi.yaml)
- [服务端集中采集和成绩文件](docs/collection.md)、[Codeforces 同步](docs/codeforces.md)及[新增平台](docs/platforms.md)
- [量化评估规则、同场选拔和缺失值处理](docs/evaluation.md)
- [数据库基线](db/schema.sql)、[统计查询](db/metrics.sql)与[后续迁移](db/migrations)
- [配置模板](.env.example)、[Compose 文件](compose.yaml)及[部署手册](docs/deployment.md)
