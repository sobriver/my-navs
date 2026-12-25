# my-navs

一个轻量的私人导航页，带后台管理和密码保护。

- 单个 Go 二进制，内嵌 SQLite，无需部署数据库服务
- 导航和备份任务数据存入 SQLite，图标保存在本地
- 导航页：分组标签、跨分组搜索（`/` 聚焦，回车打开第一个结果）、深色模式、手机适配
- 后台：分组和链接的增删改、拖拽排序、从 [dashboard-icons](https://github.com/homarr-labs/dashboard-icons) 按名称获取图标、上传或粘贴图片、导入导出备份
- 所有页面都需要先输入密码；同一 IP 连续输错 5 次锁定 15 分钟

## 部署

### 1. 构建镜像

只有推送 `v` 开头的 tag 才会触发构建，普通提交不会。Actions 会构建 `linux/amd64` 和 `linux/arm64` 两个架构的镜像，推送到 `ghcr.io/<你的用户名>/my-navs`，镜像标签就是 tag 名，同时更新 `latest`：

```bash
git tag v1.0.0
git push origin v1.0.0
```

推送后会得到 `my-navs:v1.0.0` 和 `my-navs:latest` 两个标签。

镜像默认是私有的。两种办法让 VPS 拉得到：

- 在 GitHub 的 Packages 页面把 `my-navs` 设为 Public
- 或者在 VPS 上登录：在 GitHub 创建一个只有 `read:packages` 权限的 token，然后执行 `docker login ghcr.io -u <你的用户名>`，密码填这个 token

### 2. 在 VPS 上运行

```bash
mkdir -p ~/my-navs/data && cd ~/my-navs
# 容器以非 root 用户（UID 65532）运行，数据目录要给它写权限
sudo chown 65532:65532 data
```

把仓库里的 `docker-compose.yml` 和 `.env.example` 复制过来：

```bash
cp .env.example .env
```

编辑 `.env` 设置密码，再把 `docker-compose.yml` 里的 `your-github-name` 换成你的 GitHub 用户名（小写），然后启动：

```bash
docker compose up -d
```

打开 `http://服务器IP:8080` 即可。更新版本：

```bash
docker compose pull && docker compose up -d
```

## 环境变量

| 变量 | 说明 | 默认值 |
|---|---|---|
| `NAV_PASSWORD` | 访问密码，**必填** | |
| `ADMIN_PASSWORD` | 后台密码；不设则与访问密码相同 | 同 `NAV_PASSWORD` |
| `SITE_TITLE` | 页面标题 | `我的导航` |
| `HOME_PAGE` | 首页地址，支持 `/`（导航页）或 `/admin/backups`（备份管理）；导航页始终可通过 `/navigation` 访问 | `/` |
| `SESSION_DAYS` | 登录有效天数，经常访问会自动续期 | `30` |
| `TRUST_PROXY` | 前面有反代时设为 `true`，登录限流才能拿到真实 IP | `false` |
| `HTTPS_PROXY` | 服务器访问不了 GitHub / jsDelivr 时，下载图标走的代理 | |
| `PORT` | 监听端口 | `8080` |

两个密码不同时：用访问密码登录只能看导航页，进后台需要管理密码。修改密码并重启容器后，之前的登录全部失效。

## 建议套上 HTTPS

没有 HTTPS 的话密码是明文传输的。如果 VPS 上已经有 Nginx 或 Caddy，把 compose 里的端口改成 `127.0.0.1:8080:8080`，再在 `.env` 里设置 `TRUST_PROXY=true`。

Caddy：

```
nav.example.com {
    reverse_proxy 127.0.0.1:8080
}
```

Nginx：

```nginx
location / {
    proxy_pass http://127.0.0.1:8080;
    proxy_set_header Host $host;
    proxy_set_header X-Real-IP $remote_addr;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto $scheme;
    client_max_body_size 10m;
}
```

`Host` 头必须原样转发，否则后台的保存请求会被跨站检查拦下来。

## 备份

所有数据都在 `data/` 目录：

```
data/
├── navs.db     # 分组和链接（SQLite）
├── navs.json   # 从旧版本迁移后保留的原文件（如有）
├── icons/      # 图标文件
└── .secret     # 登录会话的签名密钥
```

服务停止后可以直接复制这个目录。也可以在后台点「导出」，得到一个包含图标的导航 JSON 文件，以后用「导入」恢复。升级时首次启动会从旧的 `navs.json` 导入，随后以 SQLite 为准。

### 目录备份

在 Docker Compose 中把源目录挂载为只读，例如 `/srv/files:/backup-sources/files:ro`，并在 `.env` 设置 `BACKUP_ROOTS=/backup-sources/files`。多个根目录在 Linux 用冒号分隔，在 Windows 用分号分隔。也可以将 `/data` 加到允许范围里，应用会为当前 SQLite 数据库创建一致性快照；临时目录应位于源目录之外，并有足够磁盘空间保存该快照。

在备份任务中直接填写访问密钥 ID 和访问密钥。临时凭据还需填写会话令牌。密钥加密后存入 SQLite，恢复任务时请同时恢复 `navs.db` 和 `.secret`。编辑时密钥字段留空会保留原凭据。此前通过环境变量配置的任务仍可运行，并可在页面填写新密钥替换。凭据需允许分片上传、查询对象元数据及删除轮换对象。建议给专用备份桶配置清理未完成分片的生命周期规则，以处理进程异常退出时残留的上传。

从「管理 → 备份管理」新建任务，填容器内源目录、存储桶、存储类型和 Cron。保存后任务会自动按 Cron 执行，也可以手动执行。Cron 使用应用运行环境的系统时区，例如 `0 3 * * *` 表示每天凌晨 3 点。Docker 部署以容器时区为准，可在 Compose 使用的 `.env` 中设置 `TZ=Asia/Shanghai`。AWS S3、阿里云 OSS、腾讯云 COS 支持标准和归档存储。

「存储目录」必填，可填写对象存储中的路径前缀，例如 `backups/photos`。填写 `/` 时保存到存储桶根目录。上传完成时会检查对象名是否已存在，以防覆盖。

任务串行执行，每次使用一个 8 MiB 上传缓冲区，分片上限为 10,000，单个压缩包上限约 78 GiB。目录备份保留顶层目录、隐藏文件、空目录和符号链接。对于持续写入的数据，使用业务导出或文件系统快照作为源目录。目录和 MariaDB 备份都在压缩时直接上传，不生成本地备份包。目录备份如果包含 my-navs 的 SQLite 数据库，会在归档结束或失败时删除临时快照。

达到保留份数时，只在新对象通过大小及存储类型校验后删除旧对象。启用版本控制的桶还应配置非当前版本生命周期规则。归档等级可能有最短计费期限，过早轮换仍可能产生费用。恢复归档对象时先在云端解冻，再下载和解压。

### Hermes Agent 备份

适用于 my-navs 在 Docker 中运行、Hermes 直接安装在另一台 Linux 主机的场景。容器只需能访问远端 SSH 端口。用运行 Hermes 的 Linux 账号登录，非交互式 SSH 会话要能执行 `python3` 和官方 `hermes backup`。无需挂载远程目录、安装常驻服务或向远端提供 OSS 密钥。

1. 在「备份管理」新建「Hermes Agent 备份」，填写主机、端口、用户名及密码或无需口令的 SSH 私钥。建议使用专用密钥和 HTTPS 管理页面。默认使用远端会话的 `HERMES_HOME` 或 `~/.hermes`，从 PATH 或 `~/.local/bin/hermes` 查找命令。自定义安装可填 Linux 绝对路径。
2. 无需手动填写主机指纹。首次填写或重新输入 SSH 凭证时，系统自动信任当前连接的服务器，保存时记住主机密钥。请在可信网络中操作，并确保 SSH 服务可达。编辑或复制任务时，主机、端口、用户名和认证方式相同即可留空沿用已保存的凭证。后续主机密钥变化会中止连接，核实服务器身份后可重新输入 SSH 凭证并保存。
3. 点击「测试连接」。程序会试打包、校验并通过 SSH 读取 ZIP，测试不会写入对象存储。确认检测到的数据目录后填写 OSS、Cron 和保留份数并保存。首次建议手动执行一次，查看执行历史。ZIP 含明文密钥及授权信息，请使用私有桶、限制读取权限并开启服务端加密。

每次运行都在远端创建独立临时目录，按白名单复制默认及命名 Profile 的配置。保留 SSH 用户的 `HOME` 以便启动器找到依赖，仅将 `HERMES_HOME` 指向临时数据目录，调用 `hermes backup -o`。逐项校验配置内容，过滤 CLI 附带的额外文件。正式备份不查询版本。测试连接时即使读不到版本号，只要备份和校验成功也会通过。通过 SSH 流式传输并核对大小和 SHA256，复用现有分片上传和轮换机制。正常结束或脚本报错后清理临时目录。远端需有暂存配置及 ZIP 的磁盘空间。强制关机后可能残留 `my-navs-hermes-*` 临时目录。

- 保留模型、工具、MCP、人格、文件中的凭证及支持的消息渠道授权（如已批准配对）、插件和脚本的常用代码与配置文件、定时任务定义及必要调度状态。遇到配置符号链接会报错，请使用实际目录。
- 排除 Skills、对话、记忆、运行数据库、日志、缓存、插件运行数据和定时任务输出。任务中的上次运行时间与次数会保留，以免重置已完成的任务。外部环境变量、系统服务、额外安装的依赖、未识别的插件资源和绑定设备的登录状态无法保证迁移。依赖自定义 Skills 的功能也需要另行提供这些技能。

**恢复**时先从 OSS 下载 ZIP（归档对象需解冻），在新机安装兼容版本的 Hermes。停止旧机网关，避免机器人或定时任务重复运行。目标网关如已运行也先停止。以目标 Hermes 用户执行下列命令，导入会覆盖同名文件。

```sh
hermes import /path/to/backup.zip
```

导入成功后按原部署方式启动网关，核实模型、消息通道、MCP 和定时任务。建议先用隔离环境试恢复，再停用旧机。开发时可设置 `HERMES_TEST_CLI` 为官方命令的绝对路径，执行 `python3 -B internal/backup/hermes_remote_test.py -v`，用合成配置测试导入。

### MariaDB 备份

如果 MariaDB 容器位于已存在的 `common` Docker 网络，取消 `docker-compose.yml` 中两处 `networks` 配置的注释，并重新创建 my-navs 容器。项目镜像自带 MariaDB 11.4 的 `mariadb-dump`。裸机运行时请将 `mariadb-dump` 加入 `PATH`。

在「备份管理」里将任务类型选为「MariaDB 备份」，填写 `mariadb`、端口 `3306`、备份账号、密码和数据库名称，再配置对象存储和 Cron。数据库名称留空时，导出该账号可访问的所有数据库，并生成 `.sql.gz` 对象。保留份数填 `1`，新备份上传并通过校验后就会轮换旧备份。密码加密存入 SQLite；使用同一个主机、端口和用户名时，编辑或复制任务可留空沿用密码。

使用专用账号备份业务库时，在对应库授予 `SELECT`、`SHOW VIEW`、`TRIGGER` 和 `EVENT`，并为 `--routines` 授予 `mysql.proc` 的 `SELECT` 权限。导出使用 `--single-transaction`，适用于 InnoDB 一致性备份。导出期间避免修改表结构；MyISAM、Aria 等非事务表的在线写入不受此快照保护。可用 MariaDB 客户端在独立实例上导入解压后的 SQL，验证备份可恢复。

## 本地开发

使用 VS Code 打开项目根目录，安装 Go 扩展和它提示安装的 Delve。选择「本地调试 my-navs」并按 F5，调试控制台会显示首页和备份管理页面的链接。首页是 http://127.0.0.1:18080/ ，备份管理是 http://127.0.0.1:18080/admin/backups ，访问和管理密码均为 `local-test`。本地调试数据存放在 `.local-dev/data/`，这个目录也已设为允许备份的测试源。

在命令面板选择「任务: 运行测试任务」，运行「运行全部 Go 测试」。其中的分片上传与轮换测试使用本地模拟的 S3 服务，无需云账号。

```text
main.go                 启动入口
internal/
├── auth/               密码、会话与登录限流
├── backup/             目录备份、调度、分片上传与备份管理页面逻辑
├── fileutil/           共享的文件写入工具
├── icons/              图标获取与存储
├── navigation/         导航数据模型、SQLite 存储与旧数据迁移
└── server/             服务组装、路由与 HTTP 处理
    └── web/            按功能分组的页面模板和静态资源
```

前端使用 React 和 TypeScript。导航首页使用 Radix UI 分组选项卡和独立样式，登录、链接管理和备份管理使用 Mantine。开发环境需要 Go 1.26 以上及 Node.js 22（至少 22.12）。修改前端后先重新构建，Go 会把生成的资源嵌入应用。Docker 镜像和 VS Code 调试任务会自动构建前端。

```bash
npm --prefix frontend ci
npm --prefix frontend run build
NAV_PASSWORD=test go run .
```

然后打开 http://localhost:8080 。运行测试：

```bash
go test ./...
```
