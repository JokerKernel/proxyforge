# 构建、测试与发布

需要 Go 1.27.4 或更高版本。本仓库只管理原生 Xray/sing-box，不依赖 ProxyDock 或 Docker daemon。

## 构建

```bash
./scripts/build.sh
./proxyforge --version
```

`make build` 为快捷入口；`make cross` 构建 Linux amd64/arm64，输出到 `dist/`。构建脚本自动注入 Git 版本、提交号和 UTC 时间，可通过环境变量覆盖：

```bash
VERSION=v1.0.0 \
COMMIT=0123456789abcdef0123456789abcdef01234567 \
BUILD_DATE=2026-08-08T12:00:00Z \
OUTPUT=/tmp/proxyforge \
  ./scripts/build.sh
```

## 本地检查

```bash
go test -race ./...
go vet ./...
bash -n scripts/install.sh scripts/install_test.sh scripts/test-reality-sni.sh scripts/test-reality-sni_test.sh
bash scripts/install_test.sh
bash scripts/test-reality-sni_test.sh
```

修改配置序列化时可运行性能基准：

```bash
go test ./internal/provider/xray ./internal/provider/singbox \
  -run '^$' -bench '^BenchmarkMarshal' -benchmem
```

两个内核各自维护字段排序规则，共用 `jsonutil.MarshalOrdered`；未列入排序规则的手工字段仍会保留。

## 菜单导航与交互规范

交互菜单参考 ServerTool 的页面与按键约定：页面使用橙色粗体分类标题分组（例如内核选择菜单的“选择内核 / 快捷操作”、内核菜单的“常用 / 快捷操作”、服务端菜单的“配置管理 / 运行维护 / 线路与账号 / 快捷操作”），数字主操作使用连续编号和蓝色粗体键位，额外操作使用字母快捷操作，说明文字以灰色 `--` 分隔，返回/退出行使用黄色键位和弱化文字并单独留空。

- 顶层主菜单使用 `0`、`q`、`Q`、`exit` 或 `返回` 退出程序；其余页面同样接受这些输入返回直接上一级。确认页输入 `0/q/exit/返回` 取消后回到对应选项页，`n` 或空回车在普通确认中表示否，默认确认会明确显示 `(Y/n)`。
- 配置、状态或操作结果显示后的回车回到该选项页；菜单导航不吞掉父菜单的后续输入。
- 无效菜单输入在交互终端中清屏重绘当前页面，并在底部显示黄色 `无效选项，请重新输入`；重定向输入只提示一次。必填选择中的空回车保持等待。
- 多行粘贴仅采用第一行并丢弃其余内容，同时提示已忽略多余输入。确认框接受 `y/yes` 与 `n/no`，默认值写在提示中。
- 字母快捷键按页面列出，未显示的字母按无效输入处理，大小写不敏感。核心约定：`v` 查看、`e` 编辑/设置、`t` 测试/切换/重试、`r` 刷新/重新测试、`a` 添加、`c` 清理/清空、`d` 删除、`i` 安装/导入、`n` 下一页、`p` 上一页。

当前页面的字母快捷键：

| 页面 | 按键 | 含义 |
| --- | --- | --- |
| 内核选择 | `c` | 清理全部卸载残留 |
| 内核菜单 | `u` | 卸载并清理内核和数据 |
| 服务端配置 | `v` / `e` | 查看配置 / 编辑配置 |
| 修改配置 | `t` | REALITY SNI 候选重新检测（不修改配置） |
| 中转与落地线路 | `v` | 查看流量关系 |
| SNI 候选检测 | `e` / `t` / `r` / `n` / `p` / `pN` | 手动输入 / 切换 IPv4·IPv6 排序 / 重新测试（重测页） / 下一页 / 上一页 / 跳转第 N 页 |

导航回归测试使用模拟终端逐字输入，检查返回层级、结果暂停次数、父菜单剩余输入、无效输入重绘以及取消后配置不变：

```bash
go test ./internal/cli -run 'TestMenusReturn|TestClientMenuReturns|TestAccessMenuReturns|TestChooseMenuNumberRedraws|TestChooseMenuKeyAccepts'
```

## 原生集成测试

指定官方二进制后运行配置验收，覆盖 REALITY/TLS、客户端、中转、访问控制和设置组合：

```bash
SING_BOX_BIN=/path/to/sing-box XRAY_BIN=/path/to/xray MIHOMO_BIN=/path/to/mihomo \
  go test -v ./internal/integration
```

连接验收需要额外启用对应场景：

| 环境变量 | 场景 | 测试筛选 |
| --- | --- | --- |
| `PROXYFORGE_TLS_CONNECT_TEST=1` | TLS 客户端连接及错误指纹拒绝 | `TestRealTLSClientsConnectAndRejectWrongPins` |
| `PROXYFORGE_ACCESS_CONNECT_TEST=1` | 域名、IP/CIDR、目标端口、名单优先级和空白名单 | `TestRealAccessPolicy` |
| `PROXYFORGE_FALLBACK_CONNECT_TEST=1` | 回落域名、子域名及 Host/SNI 边界 | `TestRealFallbackDomainBoundaries` |

例如：

```bash
PROXYFORGE_TLS_CONNECT_TEST=1 \
SING_BOX_BIN=/path/to/sing-box XRAY_BIN=/path/to/xray MIHOMO_BIN=/path/to/mihomo \
  go test -v ./internal/integration -run TestRealTLSClientsConnectAndRejectWrongPins
```

缺少所需二进制或启用参数时，相应用例会跳过；测试包通过不代表真实内核验收已执行。连接测试使用临时进程和本机端口，退出时清理；仅测试配置按需放行 loopback，不改变生产模板。

`scripts/smoke-systemd.sh` 会真实安装内核、生成 443/8443 节点并检查服务，只应在一次性 systemd VM 运行。外部黑盒检测见 [REALITY SNI 检测指南](reality-sni-check.md)。

## CI 与发布

CI 在 push、Pull Request 和手动触发时运行只读 Go 格式检查、race、vet、Shell 检查及脚本测试，并构建 Linux amd64/arm64。

推送 `v` 开头的标签触发 Release：

```bash
git tag -a v1.0.0 -m "ProxyForge v1.0.0"
git push origin v1.0.0
```

发布产物为 `proxyforge_linux_amd64_<标签>`、`proxyforge_linux_arm64_<标签>`、`version` 和 `SHA256SUMS`。`version` 包含标签和换行，并参与校验。发布说明自动汇总提交与 GitHub Release Notes；可手动重新发布已有标签。
