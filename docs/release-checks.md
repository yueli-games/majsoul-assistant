# 桌面版验收

## 界面复查

界面使用 MyGo 原生控件。下列图片来自应用渲染，账号和牌谱为模拟数据。真机复查使用 macOS Apple 芯片窗口，未收录个人账户截图。

| 页面 | 人工检查内容 |
| --- | --- |
| [樱庭大厅](screenshots/home.png)和[最小窗口](screenshots/home-compact.png) | 检查头像、两种段位、星数和只读余额。分别查看两项已领、只领一项、刷新进度、查询失败和定时关闭的状态。 |
| [工具目录](screenshots/tools.png) | 四组入口、侧栏展开、切页缓存、查询时间提示、单项错误和返回导航。 |
| [离线图鉴](screenshots/gallery.png)和[礼物](screenshots/gifts.png) | 未登录时的预览、按雀士筛选、道具和礼物编号、长名称与缺图状态。 |
| [雀士](screenshots/characters.png)与[装扮](screenshots/costumes.png) | 默认与契约装扮、持有与图鉴标记、预览状态、搜索和窄窗口布局。 |
| [每日任务](screenshots/tasks.png) | 进行中、可领取和已领取三种状态，完成数、进度、铜币和只读提示。 |
| [仓库](screenshots/bag.png)和[杂货屋](screenshots/shop.png) | 品质、数量、库存、售罄和自动购买范围。 |
| [最近牌谱](screenshots/records.png) | 侧栏、顺位分布、三麻与四麻切换、正负分、滚动与复制反馈。 |
| [设置](screenshots/settings.png)和[小窗口](screenshots/settings-compact-dark.png) | 固定与随机时段、复选项的说明、滚动时保存栏的位置、运行记录入口与返回。 |
| [帮助](screenshots/help.png) | 非官方声明、登录风险、各项链接和小窗口可读性。 |

修改界面后，在默认的 1120 × 700、最小的 530 × 500 和较大窗口中查看运行截图。检查中间尺寸切换、控件对齐、文字截断、弹出提示和滚动范围。功能测试只验证业务逻辑，视觉结果以人工查看为准。

## 本机复查命令

在仓库根目录运行。竞态检测需要本机 Go 支持，公开网关探测需要联网。

```sh
CGO_ENABLED=0 go test -count=1 ./...
CGO_ENABLED=0 go vet ./...
go test -race -count=1 ./...
go run ./cmd/majsoul-assistant --tools
go run ./cmd/majsoul-assistant --probe
go run ./cmd/majsoul-assistant --window-smoke
```

- `--tools` 在本地列出查询名称。空名称、未知名称和重复名称应在登录前失败。
- `--probe` 仅检查公开配置与网关连接。`--window-smoke` 启动窗口并自动关闭。这两项都不需要游戏账户。
- 无账户时启动不登录。有模拟账户时停留在首页只登录一次，展开目录和调整窗口不重复登录。连续切页及批量读取应复用登录，窗口关闭、超时、取消和异地登录后检查请求数与跨进程账户锁。更换本地登录资料后不得沿用原连接。使用虚构角色和仓库条目验证本地筛选不触发账户查询。
- 复用连接点击首页「刷新全部」，核实一次本人资料、全部 12 项工具以及本机定时状态。检查未保存的编辑、切页去重、部分失败和取消后的已完成结果。模拟余额为零、账户不符、不同货币通知、断线及定时任务更新。异地登录后自动连接应暂停，手动刷新才重新登录。
- 在本机模拟服务上，刷新全部后于有效期内依次打开 12 项工具，每次都返回首页，额外请求共 0 次。逐项模拟过期，核对重新查询、时间戳不被浏览延长、手动强制刷新、换号隔离、错误后重查和定时任务更新。断开连接并占用账户锁时仍可查看有效缓存。
- 另用本机图片响应核对固定清单下载、暂停、重开、校验失败与单文件重取。在已安装图鉴中搜索未持有角色、查看装扮，图站请求应为零。原图文件不得进入程序包。
- 本次用临时本机模拟服务验证了一次登录查询全部、部分失败、取消、断线、关闭重开和账户锁。延迟战绩回执时，可提前复制牌谱编号，取消后仍能查看已完成的项目。还检查了月卡缺少商品编号、无有效期、时间异常及格式错误。模拟回执不能证明真实账号的当前领取状态。
- 在本地模拟月卡领取、连续两次购买和复活币领取，逐步核对余额。账户不一致时停止，有效月卡缺少商品编号时不发送领取请求。没有连接真实账户做交易或安装系统定时任务。
- 验证真实查询前确认账号已离开对局且允许登录。检查[各项查询](tools.md)输出。不要将邮箱、凭据、牌谱编号和真实回执写进测试材料。

## 发布三端安装包

在 Apple 芯片 Mac 上准备 Go、Git、Xcode 命令行工具、`jq` 和 [GitHub CLI](https://cli.github.com/)。首次使用时执行 `gh auth login --hostname github.com --web --git-protocol ssh --skip-ssh-key`，按提示在 GitHub 输入终端显示的设备码。账号需能推送标签、运行 Actions 和管理 Release。

### 发布新版本

先核对 `packaging/macos/Info.plist` 中的短版本号、`docs/release-notes.md` 的用户说明和版本链接，确保目标提交已推送到 `main`，工作区干净。将下方的 `vX.Y.Z` 换成实际版本。**命令会创建并推送标签，核验通过后公开为最新版本。**

```sh
bash scripts/publish-release.sh vX.Y.Z --push-tag
```

1. 推送标签后，GitHub Actions 在 Ubuntu 上构建 Windows 和 Linux。构建任务只读仓库，产物在云端保留 7 天。
2. 本机从同一标签建立独立目录，关闭 Go 工作区，运行测试、竞态检查和打包。Mac 包解压后复查版本、架构、最低系统、签名，并在空配置下启动测试窗口。运行期间保持本机登录并联网。
3. 本机创建草稿，**只上传 Mac ZIP**。本机目录 `release/<标签>-<提交前12位>/` 留存 Mac 包和校验文件。Windows 和 Linux 包全程留在 GitHub。
4. 云端附件任务核对 Mac 摘要，取回指定构建任务的两个包，验证内容后把 Windows 包、Linux 包和三端共用的 `SHA256SUMS.txt` 直接上传到同一草稿。只有上传任务需要写入仓库内容的权限，核验任务只读。
5. 本机通过 API 读取四份附件的摘要，重建并比对校验文件，再将草稿公开并核对最新版链接。

### 已有标签或中途失败

| 情况 | 操作 |
| --- | --- |
| 仅验证 Mac 包，不发布 | `bash scripts/package-release.sh vX.Y.Z macos` |
| 标签已推送，继续本次发布 | `bash scripts/publish-release.sh vX.Y.Z` |
| 指定已完成或仍在执行的云端任务 | `bash scripts/publish-release.sh vX.Y.Z --run 任务编号` |
| 原任务没有产物或产物已过期 | `bash scripts/publish-release.sh vX.Y.Z --dispatch`，使用当前 `main` 的流程从原标签重新构建 |
| 复核已公开版本，保留所有现有附件 | `bash scripts/publish-release.sh vX.Y.Z --verify 任务编号`，需要原来的 Mac 包和仍在保留期内的云端构建产物 |

任务编号使用 `Release` 构建任务链接末尾的数字，上传任务 `Stage release assets` 有独立编号。上传中断后保留本机产物和构建任务编号。重跑时使用同一任务，已上传且摘要一致的附件会保留。若标签、草稿内容或附件摘要不匹配，请先查明差异。已公开的版本不覆盖，修复后另发新版本。发布后请确认下载页和校验文件，可以用 `shasum -a 256 -c SHA256SUMS.txt` 检查下载的三个包。

Windows 检查 EXE 图标资源，Linux 检查执行权限和工具列表。两端仍需在相应桌面系统验证实际显示、输入和定时服务。Mac 使用本地签名，未经 Apple 公证。Windows 未做 Authenticode 签名。
