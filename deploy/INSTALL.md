# ACM Manager 1.3 安装与维护

Linux 原生发行包内含 Go 可执行文件、Vue 工作台、PostgreSQL 迁移、部署模板和 HTTP 接口说明。它不含数据库、队员、密码、采集会话或演示数据。部署机需要 PostgreSQL 18、有效的系统 CA 证书，以及可提供 HTTPS 的反向代理。应用与数据库可在同一主机运行。以下命令采用 Bash、systemd 和本机 Unix 套接字。

## 1. 核对并解包

AMD64 主机使用下列文件名。ARM64 主机请使用对应架构的文件。校验文件用于检测传输错误，请从可信发布渠道取得发行包与校验值。

```bash
set -euo pipefail
release=acm-manager-1.4.2-linux-amd64
sha256sum -c "$release.tar.gz.sha256"
sudo install -d -m 0755 /opt/acm-manager
sudo test ! -e "/opt/acm-manager/$release"
sudo tar --no-same-owner -C /opt/acm-manager -xzf "$release.tar.gz"
sudo ln -sT "$release" /opt/acm-manager/current
/opt/acm-manager/current/bin/acm version
```

首次安装使用新的空目录。若已有 `current` 链接或同名目录，请先阅读升级步骤。

## 2. 首次建立数据库与服务账号

以下以默认的本机 PostgreSQL 套接字目录 `/var/run/postgresql` 为例。数据库管理员创建独立的应用角色和业务库。角色不需要超级用户权限。使用新的数据库名称，避免误接测试库。已配置服务账号和业务库的部署跳过创建步骤。

```bash
sudo useradd --system --user-group --home-dir /var/lib/acm-manager --shell /usr/sbin/nologin acm-manager
sudo -u postgres createuser --no-superuser --no-createdb --no-createrole acm-manager
sudo -u postgres createdb --owner=acm-manager acm_manager
sudo -u postgres psql -X -v ON_ERROR_STOP=1 -c 'REVOKE ALL ON DATABASE acm_manager FROM PUBLIC'
sudo install -d -o root -g acm-manager -m 0750 /etc/acm-manager
sudo install -o root -g acm-manager -m 0640 /opt/acm-manager/current/deploy/acm-manager.env.example /etc/acm-manager/app.env
```

使用 `sudoedit /etc/acm-manager/app.env` 设置公开校队名称 `ACM_TEAM_NAME`。模板默认使用同名操作系统账号连接本机数据库，需允许本机 peer 认证。其他环境按实际情况调整 `DATABASE_URL`。同一主机多实例使用不同的 `ACM_COOKIE_NAME`、数据库和监听端口。仅在单机回环地址 HTTP 验证时才可设置 `ACM_SECURE_COOKIE=false`。

配置文件仅由部署管理员编辑。以下示例按可信 Bash 环境文件读取，请使用普通的 `变量名=值` 或双引号包住简单文本，避免 shell 表达式。不要把初始登录密码写入常驻配置。

## 3. 初始化、首登与检查

从部署管理员终端进入应用账号的 Bash。默认管理员的登录名为 `admin`，通过 `init-admin` 创建。终端会隐藏输入，每个账号使用独立的口令。仅该管理员的首次临时口令可为 9 至 72 字节。普通账号和改密后的密码均要求 10 至 72 字节。`-require-change` 要求接收者在首次登录后设置新密码，再重新登录。

```bash
sudo -u acm-manager /bin/bash
```

在新打开的 Bash 中运行以下命令。

```bash
set -euo pipefail
cd /opt/acm-manager/current
set -a
. /etc/acm-manager/app.env
set +a
./bin/acm migrate
with_initial_password() (
  read -r -s -p "请输入 $1 的初始密码 " ACM_INITIAL_PASSWORD
  printf '\n'
  export ACM_INITIAL_PASSWORD
  shift
  ./bin/acm "$@"
)
with_initial_password admin init-admin
with_initial_password COACH01 create-user -code COACH01 -name 校队教练 -role coach -require-change
./bin/acm check
exit
```

`check` 核对数据库版本、最少一名可用教练、运行配置和前端入口，无需启用外站同步。它不会启动服务器、写入业务数据或检查远端账号登录状态。`init-admin` 遇到已存在的管理员时会拒绝覆盖。首次初始化后不要再执行。需要无终端初始化时，指定服务账号可读的短期 `ACM_INITIAL_PASSWORD_FILE` 文件，用完后从运行环境中移除并妥善销毁。

## 4. 启动与访问

回到部署管理员终端后运行如下命令。

```bash
sudo install -m 0644 /opt/acm-manager/current/deploy/acm-manager.service /etc/systemd/system/acm-manager.service
sudo systemctl daemon-reload
sudo systemctl enable --now acm-manager.service
sudo systemctl status --no-pager acm-manager.service
curl -fsS http://127.0.0.1:8080/healthz
```

默认仅监听 127.0.0.1。已有证书的同机 Nginx 站点可使用以下片段，工作台和 API 应位于同一 HTTPS 域名的根目录。

```nginx
location / {
    proxy_pass http://127.0.0.1:8080;
    proxy_set_header Host $http_host;
    proxy_set_header X-Forwarded-Proto $scheme;
    client_max_body_size 6m;
    proxy_read_timeout 65s;
}
```

通过校队 HTTPS 域名打开首页，分别验证管理员和教练首次改密、重新登录与退出。管理员进入「采集状态」，教练也可从「平台账号」查看各平台最近成功时间与失败统计。使用 `journalctl -u acm-manager.service -n 80` 排查启动问题。

## 5. 投入使用

1. 教练在「成员管理」下载批量入队 CSV 模板，填写队内编号、姓名及可选的平台标识。每批至多 100 人。预览无冲突后确认。每人初始密码只返回一次，应分开交付，勿把整份文件发到群里。关闭后若遗失，请单独重置。
2. 核验账号归属。默认自动收录牛客系列和 Codeforces Div 赛历，洛谷比赛默认手动刷新。公开日程无需队员绑定。自动收录不生成考勤。赛果按核验账号匹配，需教练预览、确认和定榜。VJudge 自办赛仍可通过文件补录。
3. 在「训练评估 → 竞赛表现」核对牛客与 Codeforces 的累计积分和加权均分。单场权重为 1.0、1.5、2.0 或 2.5。计分赛优先按可信满分计算，否则使用已核验题单的赛内通过率。考勤、任务与同场选拔独立复核。
4. 教练在「训练档案 → 团队周报」选择上周、队员与报告种类。确认后仅发布可发布的记录，保留旧版本。处理暂缓项后可再次预览。不要用未核实的资料进行正式考核。

`ACM_CONTEST_INTERVAL` 与 `ACM_SYNC_INTERVAL` 分别控制自动赛程和账号同步（CF 提交、洛谷练习汇总），默认均为 `30m`，设为 `0s` 则只保留手动操作。可选的 `ACM_NOWCODER_SCHOOL` 使用完整校名。匿名榜单可能被截断，缺席不能据此推断。若有授权专用账号，在管理员管理的只读文件中保存单行会话，由 `ACM_NOWCODER_SESSION_FILE` 指向其绝对路径。该专用账号读取比赛详情和榜单时采用 Android Chrome 159 手机浏览器的标准 User-Agent，服务端在每页榜单读取前后核对比赛页的登录状态和访问者 UID。若登录失效、身份发生变化或无法核验，停止本次采集。不要写入仓库、日志或发行包。

### 个人账号设置

在「个人菜单 → 账号设置」修改密码、管理平台账号或选用 QQ 头像。自动获取头像需要应用服务可通过 HTTPS 访问 `q1.qlogo.cn`。QQ 号和重新编码后的头像随数据库备份保存，请妥善保管。网络异常时可以稍后点击「刷新头像」或「重试获取头像」。

### 组长授权采集

管理员在「成员管理」授予在队学生组长职责。每支校队可有多位组长。组长保留个人训练数据，能够刷新公共赛历，不获得教练审批权。建议为采集单独准备平台允许使用的最小权限会话。平台标识先由教练核验，随后由组长本人在「个人菜单 → 采集授权」启用，记录页面上显示的授权编号。

1. 由主机管理员创建独立目录，例如 `sudo install -d -m 0700 -o acm-manager -g acm-manager /etc/acm-manager/collectors`。在 `/etc/acm-manager/app.env` 中设置 `ACM_COLLECTOR_DIR=/etc/acm-manager/collectors`，重启服务。目录不可使用符号链接。部署时只需设置一次。
2. 取得本次授权对应的专用会话文件后，按第 3 节进入应用账号并加载配置。执行 `./bin/acm install-collector -grant "$GRANT_ID" < "$AUTHORIZED_SESSION"`。变量分别指本次授权编号和操作员可读的私有文件路径。命令只接受文件或管道输入。不要在网页、命令行参数、工单或仓库粘贴会话或平台密码。
3. 当前支持牛客个人赛时榜，以及洛谷可见的个人赛榜单和主页练习汇总。两个平台的授权分别安装，严禁复用会话。授权文件为该平台认可的单行会话内容，不带请求头字段名，不超过 8192 字节。文件就绪后，服务端在实际取榜时核对登录 UID。文件就绪不等同于身份验证成功。轮换使用相同命令，换人或撤销授权后须使用新的授权编号。
4. 校队服务会使用所有可用的组长来源，每轮最多同时 4 个，剩余顺序排队。多个账号共享同一个平台频率限制。按可信平台版本、同轮一致性及每位组长一票进行核对。冲突无法解决时保留已有成绩并停止本轮确认。撤销、归档、重置或解绑后旧授权失效，部署人员应及时清理失效文件，并在平台侧终止不再使用的会话。

Codeforces 日程、榜单和提交使用公开接口，不需要组长会话。没有已配置文件的组长来源时使用既有的专用部署账号或公开范围。如所有已配置的组长会话都过期或身份不符，须先核实或更新授权。受限公开榜缺少版本依据时，已匹配到队员的授权榜会保留。专用会话文件不随数据库备份保存，恢复时使用新的空目录，复核备份时间点之后的撤权记录，重新取得有效授权后再启用采集。

### 洛谷训练明细

默认启用 `ACM_LUOGU=true`，设为 `false` 后保留手动导入和历史查询。默认 `ACM_LUOGU_AUTO_CONTESTS=false`，保留手动刷新和历史比赛，不定时拉取洛谷赛程和终榜。设为 `true` 且 `ACM_CONTEST_INTERVAL` 非零时开启定时采集。比赛开关不影响练习汇总和插件上报。普通账号可用，无需高级团队。主页展示的数量不能证明某次提交的题号、时间或判题状态，未披露的日期不会自动记零。

教练打开「平台账号 → 导入洛谷提交」，下载模板并填入校队自有或获准使用的明细，按 UID 核对、预览并确认。每个文件使用 UTF-8，最多 2 MiB、1 万条记录。重判更新需要填写原因。本人及教练可以在「训练详情」查看 7、30、90 或 180 天的提交趋势和逐题记录。系统不爬取洛谷提交列表，不保存源代码。参见[洛谷站务公告](https://www.luogu.com.cn/discuss/1368593)。

### 可选的本人记录插件

队员在「账号设置 → 平台账号」点击「下载插件」，网页会将当前工作台地址预填到安装包并打开侧载教程。首次安装核对地址后即可配对，升级保留原设置。请使用网页按钮下载，静态 ZIP 仅为通用模板。反向代理需允许访问随网页发布的 `/assets/acm-luogu-版本号.zip`。仅在平台允许且本人自愿时启用，参阅[洛谷站务公告](https://www.luogu.com.cn/discuss/1368593)。从源码根目录执行 `make -C extension package` 构建通用插件。队员可在「服务器设置」中保存校队 HTTPS 源站。插件 1.1.1 起也允许可信局域网中的私有 IPv4 HTTP 地址。HTTP 传输没有加密，切勿将该入口暴露到公网。更换地址后需在新工作台首次配对，无需重新打包。

队员先由教练核验本人洛谷绑定，再在「平台账号 → 记录插件」生成一次性配对码。生成新码、撤销配对、改密、重置、归档和解绑均使旧设备授权失效。解绑清理该绑定的设备观察记录，已确认的训练事实保留。设备仅能上报，不能查询队内数据。教练在「平台账号 → 设备上报」核对后再确认，原始观察不直接计分。

插件的连接测试使用 `GET /healthz`。反向代理须允许 `POST /api/v1/passive/luogu/pair` 和 `POST /api/v1/passive/luogu/events`，后者原样传递 Authorization 头。严禁记录请求或响应正文、配对码及令牌。不需要对外开放通配跨域访问。恢复旧库时避免恢复旧设备授权，可在停服期间清空 `luogu_device` 后让本人重新配对，不影响已确认的成绩。

## 6. 恢复访问

常规密码重置使用管理员或教练页面。若管理员无法登录，由有权访问业务库的主机管理员按第 3 节进入应用账号，载入同一配置后运行下列命令。请确保队内编号准确。操作会撤销该账号全部会话并要求首次改密，不恢复被归档的账号。

```bash
(
  read -r -s -p '新的临时密码 ' ACM_INITIAL_PASSWORD
  printf '\n'
  export ACM_INITIAL_PASSWORD
  ./bin/acm reset-password -code admin
)
```

## 7. 备份、升级和回退

部署前保留当前版本目录、配置与数据。以下示例使用本机默认库。若已切换数据库，先将 `live_db` 改为应用实际使用的库名。备份含训练记录和口令摘要，请加密后另存到受控位置。

```bash
set -euo pipefail
umask 077
live_db=acm_manager
archive="$PWD/acm-$(date -u +%Y%m%dT%H%M%SZ).dump"
sudo systemctl stop acm-manager
sudo -u postgres pg_dump -Fc --no-owner --no-privileges --exclude-table-data=public.app_session "$live_db" > "$archive.part"
pg_restore --list "$archive.part" >/dev/null
mv "$archive.part" "$archive"
```

升级时先解包新版本到独立目录，停止写入并完成备份，再切换 `current` 链接。使用第 3 节的应用账号和配置只运行 `migrate`、`check`。如果系统服务模板有变更，请比较更新后重新加载 systemd。最后运行 `sudo systemctl start acm-manager`，核对健康、登录和代表性报告。从 1.2 升级时，迁移 011 建立独立的设备配对和上报表，原有账号不会自动开启插件。从 1.1 升级时，迁移 010 增加独立的账号练习汇总表，不改变已配置的组长、平台绑定、授权及提交记录。由 1.0 升级时，迁移 007 至 009 将建立组长职责、采集授权与带来源的回执。原成员默认不具备组长职责。更早版本的迁移 006 会扫描历史任务建立索引，大库应预留维护窗口。若首次安装发生在迁移管理引入之前，仅在核实已完整执行原始基线后使用 `migrate -adopt-baseline`。

还原演练请使用独立空库，保留原库。下例沿用上面的备份路径。

```bash
restore_db="acm_restore_$(date -u +%Y%m%d%H%M%S)"
sudo -u postgres createdb --owner=acm-manager "$restore_db"
sudo -u postgres pg_restore --role=acm-manager --single-transaction --no-owner --no-privileges -d "$restore_db" < "$archive"
sudo -u postgres psql -X -v ON_ERROR_STOP=1 -d "$restore_db" \
  -c 'SELECT count(*) FROM member' -c 'SELECT count(*) FROM result' \
  -c 'SELECT purpose,count(*),max(revision) FROM report_snapshot GROUP BY purpose' \
  -c 'SELECT count(*) FROM app_session'
```

核对成员数、成绩数、快照版本及会话数为 0。实际回退时，在保留升级后数据库的前提下，将 `current` 与 `DATABASE_URL` 一起指向匹配的旧版与恢复库，运行 `check` 并验证登录后再恢复服务。请核对备份时间点之后的新增操作，防止遗失数据。
