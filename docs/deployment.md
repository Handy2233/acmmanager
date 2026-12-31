# 部署、升级与恢复

已有 PostgreSQL 时，也可按[原生 Linux 发行包安装说明](../deploy/INSTALL.md)直接部署。以下使用 Linux 容器、Docker Engine 和 **Docker Compose 2.23.1 或更新版本**。初始数据库角色通过 [Compose 内联配置](https://docs.docker.com/reference/compose-file/configs/) 创建。下文命令在仓库根目录用 Bash 运行。

[Compose](../compose.yaml) 只启动 `postgres` 和 `app`。PostgreSQL 18 使用内部网络和命名卷 `pgdata`，不发布数据库端口。Go 进程以 UID/GID 10001 运行，同时提供 Vue 页面、API 与后台同步。宿主机固定监听 `127.0.0.1`，默认端口 8080。正式访问由同机 HTTPS 反向代理转发。

## 首次启动

### 1. 设置部署环境

从[配置模板](../.env.example)生成新的 `.env`，脚本遇到已有文件会停止。两个不同密码分别用于 PostgreSQL 维护账号与应用数据库角色。这里生成的十六进制随机串无须 URL 转义。

```bash
(
  set -eu
  umask 077
  test ! -e .env || { echo '.env 已存在，请保留原配置' >&2; exit 1; }
  db_admin=$(openssl rand -hex 32)
  db_app=$(openssl rand -hex 32)
  while IFS= read -r line; do
    case "$line" in
      POSTGRES_PASSWORD=) printf 'POSTGRES_PASSWORD=%s\n' "$db_admin" ;;
      ACM_DB_PASSWORD=)   printf 'ACM_DB_PASSWORD=%s\n' "$db_app" ;;
      *)                  printf '%s\n' "$line" ;;
    esac
  done < .env.example > .env
)
docker compose config -q
```

`.env`、数据库备份和平台会话均只供部署管理员使用，禁止提交或公开。数据库密码以容器环境变量注入，能访问 Docker 管理接口的人员也可能读取。检查配置用 `docker compose config -q`，不要分享未经脱敏的完整配置、容器环境或日志。生产环境应限制 Docker 管理权限，并将密钥另行保管。

- `ACM_TEAM_NAME` 为显示在登录页和工作台的校队名称，最多 48 字，不能包含换行。`ACM_COOKIE_NAME` 默认为 `acm_session`，同主机的不同实例应使用不同名称，避免浏览器覆盖会话。名称须以字母开头，仅用英文字母、数字、短横线和下划线，最多 64 个字符。
- `ACM_SECURE_COOKIE=true` 用于 HTTPS。仅在开发机通过本地 HTTP 试用时改为 `false`，恢复 HTTPS 后重新创建应用容器。
- 赛程采集和个人提交各有独立的[同步开关](#同步开关)。默认启用牛客与 Codeforces，凭公开数据就可以获取比赛日程。
- `ACM_DB_NAME` 默认 `acm_manager`，只在切换到已经还原的数据库时修改。应用使用 `postgres://acm_app@postgres:5432/acm_manager?sslmode=disable`，密码由 `PGPASSWORD` 提供。该地址仅适用于同机 Compose 私有网络，跨主机数据库应按实际环境配置 TLS。
- 使用 [PostgreSQL 18 官方镜像](https://hub.docker.com/_/postgres) 时数据卷挂在 `/var/lib/postgresql`。固定 Compose 项目名或仓库目录，避免意外创建不同的空卷。初始化配置和密码仅对空卷生效。已有数据库轮换密码时必须同时更新数据库角色和部署配置。

### 2. 构建和初始化

```bash
docker compose build app
docker compose up -d --wait postgres
docker compose run --rm --no-deps app migrate
```

[Dockerfile](../Dockerfile) 在独立阶段使用 Node 24 构建 Vue、Go 1.26 编译服务端。运行镜像包含应用、静态资源、CA 证书和数据库迁移文件。增加新的前端资源类型或构建输入时，同步核对 [.dockerignore](../.dockerignore) 的白名单。

首次启动会建立 `acm_app` 作为业务数据库所有者，用于迁移和应用连接。它没有集群超级用户、创建角色或创建数据库的权限。健康检查会验证该账号能够以密码连接 `ACM_DB_NAME` 指定的数据库，切换到已还原的数据库后也检查新库。

只对已经人工完整执行原始 `db/schema.sql` 与 `db/metrics.sql`、尚未建立迁移记录的旧库，在核对结构和备份后使用 `app migrate -adopt-baseline`。新数据库直接运行普通迁移。已应用的 SQL 保持不变，后续变更在 `db/migrations/` 中按文件名顺序追加。

`serve` 和 `create-user` 启动时均会只读核对数据库迁移记录与当前版本的 SQL 文件。出现待执行文件时，在备份后执行 `migrate`。如果记录有缺口、校验值不一致或数据库版本超前，请核对应用版本与恢复库，保留现有记录。独立运行二进制时默认从工作目录的 `db/` 读取文件，可用 `ACM_DB_DIR` 指定同一版本的数据库目录。

### 3. 创建负责人与教练

以下命令在终端内隐藏输入密码，每次只向临时创建账号的容器传入一个初始密码。默认管理员的队内编号是 `admin`。仅此账号的首次临时口令可为 9 至 72 字节，教练初始密码与所有新密码均为 10 至 72 字节。部署人独立提供口令，不能将其放进镜像或公开配置。

```bash
with_initial_password() (
  set -eu
  read -r -s -p "请输入 $1 的独立密码 " ACM_INITIAL_PASSWORD
  printf '\n'
  export ACM_INITIAL_PASSWORD
  shift
  docker compose run --rm --no-deps -T -e ACM_INITIAL_PASSWORD app "$@"
)
with_initial_password admin init-admin
with_initial_password COACH01 create-user -code COACH01 -name 校队教练 -role coach -require-change
```

初次登录需改密。管理员维护账号，教练负责比赛、复核和考核发布。使用各自的个人账号，不共用密码。应用日常启动不需要初始密码。已有账号无需在升级时再次创建。`init-admin` 只用于新库。若旧版只有一名仍处于待改密状态且没有活跃会话的管理员，可在核对身份和备份后显式指定 `init-admin -pending-code 旧编号`，保留原 ID 并设为 `admin`。已启用的管理员账号不会被此命令覆盖。

### 4. 启动与检查

```bash
docker compose run --rm --no-deps app version
docker compose run --rm --no-deps app check
docker compose up -d --no-build --wait app
docker compose ps
curl -fsS http://127.0.0.1:8080/healthz
```

若改过 `ACM_PORT`，同步调整检查地址。`/healthz` 返回 `{"status":"ok"}` 表示服务可以访问数据库。还要从实际访问域名打开首页，分别用教练和队员身份验证登录、名册权限和一场比赛的成绩展示。

同机 HTTPS 代理应保留原请求的 Host，并将页面、静态资源、API 全部转发到同一地址。以下为已有 TLS 站点中的 Nginx 片段。

```nginx
location / {
    proxy_pass http://127.0.0.1:8080;
    proxy_set_header Host $http_host;
    proxy_set_header X-Forwarded-Proto $scheme;
    client_max_body_size 6m;
    proxy_read_timeout 65s;
}
```

## 账号恢复和发布检查

如部署管理员无法登录，先核对队内编号，再在有权限的部署机运行下列命令。重置只影响目标账号，撤销它的现有会话并要求修改临时密码。不会解除归档。初始密码请单独交付，切勿写入 `.env`。

```bash
(
  set -eu
  read -r -s -p '管理员的新临时密码 ' ACM_INITIAL_PASSWORD
  printf '\n'
  export ACM_INITIAL_PASSWORD
  docker compose run --rm --no-deps -T -e ACM_INITIAL_PASSWORD app reset-password -code admin
)
```

应用启动时同时载入首页和静态资源，更新界面后需重启对应实例。`check` 只读取当前安装环境，检查迁移、登录账号、监听配置和前端入口。它不核验外站登录状态，平台实际连通性由教练在「采集状态」复核。开发机使用独立 Vite 服务时可以设置 `ACM_API_ONLY=true` 只启动 Go API，正式的同源部署保持默认。

## QQ 头像

绑定、换绑或主动刷新时，Go 服务通过 HTTPS 向 `q1.qlogo.cn` 请求该号码的公开头像，验证图片并重新编码为 PNG。页面通过同源接口读取已保存的副本，不需要在浏览器或反向代理中放宽图片来源。若服务器无法访问腾讯，仍可保存号码，稍后在「账号设置」重试。仅刷新原号码失败时会保留原头像。

此功能不使用 QQ 密码，不核验号码归属。备份中包含用户填写的号码和本地头像，应按校队成员资料保管。解绑会清除当前数据库中的号码与头像。

## 同步开关

| 变量 | 默认值 | 设置方式 |
|---|---|---|
| `ACM_CONTEST_INTERVAL` | `30m` | 自动刷新赛程的间隔。开启时后台还会检查近期比赛的赛后榜单。设为 `0s` 可同时停用这两项自动任务，保留教练、组长的手动刷新和教练单场同步 |
| `ACM_SYNC_INTERVAL` | `30m` | 已核验个人账号的同步周期。设为 `0s` 只停用个人提交的定时同步，队员仍可手动同步本人的已核验账号 |
| `ACM_NOWCODER` | `true` | 设为 `false` 关闭牛客远程日程和榜单访问 |
| `ACM_COLLECTOR_DIR` | 空 | 可选。Linux 上供组长授权使用的容器内独立目录。设置路径即可，禁止填入会话内容 |
| `ACM_LUOGU` | `true` | 设为 `false` 关闭洛谷赛历、榜单与主页练习汇总的远程读取，保留账号和明细导入 |
| `ACM_LUOGU_AUTO_CONTESTS` | `false` | 洛谷比赛默认仅手动刷新。设为 `true` 后，须同时启用 `ACM_LUOGU` 且 `ACM_CONTEST_INTERVAL` 非零才会定时读取赛程和近期终榜。此开关不影响练习汇总与插件上报 |
| `ACM_CODEFORCES` | `true` | 设为 `false` 关闭 Codeforces 远程日程、榜单和个人提交访问 |

两个周期都接受 Go 时长，如 `30m` 或 `1h`。非零值最短为 `1m`。如只想保留自动赛程和赛果匹配，可保持 `ACM_CONTEST_INTERVAL=30m` 并设置 `ACM_SYNC_INTERVAL=0s`。关闭单个平台远程能力会隐藏其赛程刷新入口，保留已有数据、账号绑定和文件导入。修改运行配置后执行以下命令。

```bash
docker compose config -q
docker compose up -d --no-build --force-recreate --wait app
```

开启的来源需要访问对应的 HTTPS 站点 `ac.nowcoder.com`、`www.luogu.com.cn` 和 `codeforces.com`。首次启动后，用教练账号打开「训练赛」，检查最近成功时间和场次数。已有日程按上次检查时间判断是否到期。即使没有任何队员账号也应能看到近期公开赛程。只有相应平台存在在队且已核验的账号时，才会自动拉取赛后榜单。榜单匹配不会自动生成考勤、确认成绩或发布终榜。

健康检查通过并不保证外站可达。若日程刷新失败，保留上次成功的结果，检查出口、授权状态和来源提示，再由教练手动刷新。单场结果缺失时核对学校筛选、账号归属、封榜状态和公开范围，必要时按[集中采集与文件补录](collection.md)处理。Codeforces 的个人提交和赛时排名分别采集，详见 [Codeforces 接入](codeforces.md)。

## 可选的牛客专用账号

`ACM_NOWCODER_SCHOOL` 可选填平台显示的完整学校名称。仅在读取榜单时按学校筛选，公开赛程范围不受影响。学校未填写或写法不一致的账号可能被排除。校队身份仍要按已核验的 UID 匹配。默认不提供会话文件，数据范围受公开接口限制。

如需使用经授权的校队专用账号，在部署机的 `local/nowcoder.session` 单独保管单行 HTTP Cookie 内容，省略头部字段名。仅允许管理员和容器内的服务账号读取。将以下配置保存到 `local/compose.nowcoder.yaml`，只读挂载该文件。

```yaml
services:
  app:
    volumes:
      - type: bind
        source: ./local/nowcoder.session
        target: /run/acm-nowcoder-session
        read_only: true
        bind:
          create_host_path: false
```

在 Linux 部署机的 `.env` 中添加 `COMPOSE_FILE=compose.yaml:local/compose.nowcoder.yaml`，并把 `ACM_NOWCODER_SESSION_FILE` 设为容器内路径 `/run/acm-nowcoder-session`。按宿主机的 UID 映射设置文件权限。例如，普通 Linux Docker 环境可让文件属于管理员、组为 10001、权限为 0640。不要授予所有用户读取权限。

```bash
docker compose config -q
docker compose up -d --no-build --force-recreate --wait app
docker compose exec -T app test -r /run/acm-nowcoder-session
```

会话只供服务端访问固定牛客站点。重新同步一场已结束的比赛，可在比赛详情核对专用账号的验证提示和实际榜单范围。登录状态无法确认时，本次采集会停止。替换会话文件后需重新创建应用容器。停用时移除覆盖文件配置并清空会话文件路径，再重新创建应用。

## 多组长采集

牛客个人榜与[洛谷个人赛和可见练习汇总](luogu.md)可以借助多名组长提供的授权交叉核对。Codeforces 使用公开 API，无需配置会话。先由管理员在「成员管理」任命组长，经教练核实绑定后，组长在「个人菜单 → 采集授权」为自己的账号开启授权，记下授权编号。详情见[多来源核对](collection.md#多来源核对)。

以下示例适用于普通 Linux Docker 主机。按实际 UID 映射调整目录所有者，容器内进程以 UID 和 GID 10001 运行。每套部署使用独立目录，路径中不要包含符号链接。

```bash
mkdir -p local
sudo install -d -m 0700 -o 10001 -g 10001 "$PWD/local/collectors"
```

将下面的配置保存为 `local/compose.collectors.yaml`。日常服务只读挂载授权目录。

```yaml
services:
  app:
    volumes:
      - type: bind
        source: ./local/collectors
        target: /run/acm-collectors
        read_only: true
        bind:
          create_host_path: false
```

在 `.env` 设置 `ACM_COLLECTOR_DIR=/run/acm-collectors` 和 `COMPOSE_FILE=compose.yaml:local/compose.collectors.yaml`。如果还要保留上节的独立专用账号，可在文件列表末尾追加 `:local/compose.nowcoder.yaml`。配置完成后执行以下检查和重载。

```bash
docker compose config -q
docker compose up -d --no-build --force-recreate --wait app
docker compose exec -T app test -x /run/acm-collectors
```

为每份授权单独安装会话。令 `GRANT_ID` 为该账号当前的授权编号，`AUTHORIZED_SESSION` 为操作员可读的授权文件路径。文件使用平台允许的单行 Cookie 内容，省略头部字段名，含换行符最多 8192 字节。不要把内容放进命令参数、环境变量、网页或工单。以下一次性维护容器只使用基础 Compose 文件，临时获得授权目录的写权限。

```bash
docker compose -f compose.yaml run --rm --no-deps -T \
  -v "$PWD/local/collectors:/run/acm-collectors:rw" \
  -e ACM_COLLECTOR_DIR=/run/acm-collectors \
  app install-collector -grant "$GRANT_ID" < "$AUTHORIZED_SESSION"
```

命令先检查授权及文件格式，再原子替换目录下的 `nowcoder/<授权编号>.session` 或 `luogu/<授权编号>.session`，权限为 0600。轮换时使用相同命令。文件就绪后无需重启，下一轮榜单请求会核验实际 UID。身份不符或会话过期时，该来源暂停，更新授权文件后重试。没有可读取的组长文件时，服务端沿用专用账号或公开范围。

撤权时，先在工作台撤销授权或组长职责，再由部署人员清理对应旧文件并在平台终止旧会话。重新开启授权会获得新编号。授权目录应与数据库备份分开保管。恢复旧库时先使用空目录并关闭外部采集，核对备份以来的授权变更，重新取得当前有效授权后再启用。不得直接复用其他部署或时间点的授权目录。

## 可选浏览器插件

工作台构建时使用 GNU Make 和 Python 3 从插件源码生成通用 ZIP，Docker 构建阶段已包含相应依赖。队员在「账号设置 → 平台账号」中下载或单独查看安装教程。通过网页下载时，浏览器按当前源站写入默认服务器和对应主机权限，保留端口，不含页面路径、查询参数、登录凭证或配对信息。首次安装优先使用包内地址，升级保留原设置。直接分发静态 ZIP 仍是通用包，部署在反向代理后也应让队员通过工作台按钮下载。请随网页完整发布 `web/dist/assets/` 下的 ZIP。参见[独立打包及配对](../extension/README.md)。公网校队工作台须使用 HTTPS。插件 1.1.1 起也可连接可信局域网中的私有 IPv4 HTTP 地址。HTTP 传输未加密，应确保只允许可信网段访问。代理要转发设备的 Authorization 头，勿记录敏感请求和响应。配对和上传分别使用 `/api/v1/passive/luogu/pair` 和 `/api/v1/passive/luogu/events`，无需启用通配 CORS。插件 1.1.0 起可在「服务器设置」中更换源站地址，手动连接测试使用 `GET /healthz`。工作台管理设备仍使用同源会话和 CSRF 检查。

迁移 011 增加设备身份和独立上报表，不自动配对已有成员。恢复备份时旧授权可能已撤销，建议恢复到隔离环境后撤销旧设备身份，再恢复服务并重新配对。

## 升级和备份

在维护窗口进行。保留可工作的旧镜像、旧版部署配置、备份和对应版本号。迁移 010 新增账号练习汇总表，保留已有组长和授权。仅从 1.0 升级时，迁移 007 至 009 首次增加组长职责、授权及来源回执，原成员的组长职责默认关闭。更早的迁移 006 对作业表增加两项局部索引。写入前停止应用，为已有大量历史任务的实例预留索引构建时间。遇到超时应确认事务已回滚、解除锁等待后再执行迁移。下例读取运行中的 PostgreSQL 容器所配置的应用数据库名。先确认容器已按当前部署配置启动。

```bash
set -euo pipefail
umask 077
live_db="$(docker compose exec -T postgres printenv ACM_DB_NAME)"
test -n "$live_db"
mkdir -p local/backups
backup="local/backups/$(date -u +%Y%m%dT%H%M%SZ).dump"
docker image tag "$(docker compose images -q app)" acm-manager:before-upgrade
docker compose build app
docker compose stop app
docker compose exec -T postgres pg_dump -U postgres -d "$live_db" \
  -Fc --no-owner --no-privileges --exclude-table-data=public.app_session > "$backup.part"
docker compose exec -T postgres pg_restore --list < "$backup.part" > /dev/null
mv "$backup.part" "$backup"
docker compose run --rm --no-deps app migrate
docker compose up -d --no-build --wait app
```

[自定义格式备份](https://www.postgresql.org/docs/18/app-pgdump.html)不含会话数据，恢复后所有人需重新登录。备份仍含个人训练记录和口令摘要，应加密保存到异机并定期做恢复演练。检查归档目录只能证明目录可读，不能替代恢复验证。若停服后备份失败，先用原镜像和未变更数据库恢复服务，再排查原因。

## 恢复演练与版本回退

保留现用库，另建一个未占用的数据库。还原前确认备份来自可信来源。下面的 `backup` 指向上一步已核实的归档，也可手动设置为其他备份路径。

```bash
set -euo pipefail
restore_db="acm_restore_$(date -u +%Y%m%d%H%M%S)"
docker compose exec -T postgres createdb -U postgres --owner=acm_app "$restore_db"
docker compose exec -T postgres pg_restore -U postgres --role=acm_app \
  --single-transaction --no-owner --no-privileges -d "$restore_db" < "$backup"
docker compose exec -T postgres psql -X -U postgres -d "$restore_db" -v ON_ERROR_STOP=1 \
  -c 'SET ROLE acm_app' \
  -c 'SELECT role,count(*) FROM member GROUP BY role' \
  -c 'SELECT count(*) FROM result' \
  -c 'SELECT purpose,count(*),max(revision) FROM report_snapshot GROUP BY purpose' \
  -c 'SELECT count(*) FROM app_session'
```

[单事务还原](https://www.postgresql.org/docs/18/app-pgrestore.html)失败时不会留下部分还原的数据。将输出与备份时保存的基准核对，抽查一份具体报告和一条成绩，确认会话数为零。演练到此为止，原应用和现用库保持不变。

需要实际回退时，先停止应用写入，保留升级后的数据库与审计记录。核对升级后是否新增成绩或发布报告，避免遗漏。将 `.env` 的 `ACM_IMAGE` 改为 `acm-manager:before-upgrade`，`ACM_DB_NAME` 改为已核实的恢复库名，使用兼容的旧版配置执行 `docker compose up -d --no-build --wait postgres app`。确认登录、角色和报告正确后再恢复服务，补录维护窗口内缺失的已核实变更。不要在排障或回退时删除原数据卷。
