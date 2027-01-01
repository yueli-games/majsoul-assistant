# 雀魂助手查询工具

打开「全部工具」查看四组目录。已保存账户时，启动助手会自动登录并同步首页。请先结束对局，登录可能使其他设备下线。浏览目录、展开分组、筛选、搜索和复制均在本机完成。

「刷新」立即读取当前工具。首页和工具目录的「刷新全部」共用同一组查询，更新本机定时状态、账户资料和铜币，并依次读取下表中的 12 项。工具页不能发起购买、领取、送礼或修改收藏。

## 切页缓存

同一窗口复用当前账号最近一次成功的查询。打开工具时，已有有效数据就直接显示，缺少数据或过期才自动查询。首页同步和「刷新全部」取得的结果也能复用。悬停在查询时间上可查看本页的缓存时长。切页不会延长有效期。

| 最长保留时间 | 数据 |
| --- | --- |
| 1 分钟 | 账户资料与铜币、复活币、月卡、杂货屋、邮件、友人 |
| 2 分钟 | 牌谱、战绩、任务、仓库 |
| 5 分钟 | 收藏、雀士、成就 |

复活币、月卡、任务、货架和雀士送礼次数跨过每日重置时间会失效。月卡或待领附件到期也会使对应页面失效。余额变动会清除复活币、货架和仓库的旧结果。执行后窗口会清除受影响的旧结果，「立即执行」还会显示本次核实的余额和领取状态。

「刷新」和「刷新全部」都直接请求服务器。工具结果只留在窗口内存里，换号或关窗会清空。查询失败不会延长缓存时间。命令行查询、立即执行和定时任务均独立核对所需数据。

快速切换会合并 220 毫秒内的点击。窗口复用同一连接，空闲两分钟断开，不轮询。查看有效缓存不需要连接。登录失败、收到异地登录或退出通知后，自动连接会暂停，手动刷新或立即执行可能重新登录。每次运行命令行查询会单独登录。

## 选择命令

以编译好的程序为例，以下命令独立运行。在应用包所在目录可以用 `./雀魂助手.app/Contents/MacOS/MajsoulAssistant` 替换 `./majsoul-assistant`。

```sh
./majsoul-assistant --help
./majsoul-assistant --tools
./majsoul-assistant --cache-art
./majsoul-assistant --query records,stats,favorites
./majsoul-assistant --query tasks,bag,shop
./majsoul-assistant --query all
```

`--tools` 离线输出含 `key`、`title`、`detail` 的数组。查询只接受下表的名称，多个名称用半角逗号连接。重复、未知或空名称均在联网前拒绝。不接受任意方法名、其他玩家编号或密码参数。

## 12 项查询

桌面和命令行共用 [majsoul-go](https://github.com/yueli-games/majsoul-go) 的只读查询。表中的方法名可在 [SDK 接口索引](https://github.com/yueli-games/majsoul-go/blob/main/docs/api.md) 中查到验证状态。

新连接从登录回执取得余额。SDK 依次处理该连接上的 `NotifyAccountUpdate` 铜币变动（编号 `100002`，取 `final`）和本人资料中的 `gold`。资料省略 `gold` 时沿用服务器上一次报告的余额，明确返回 0 时清零。没有可靠余额时，`balance_known` 为 `false`，不可使用 `balance` 判断资格。复用连接打开复活币或杂货屋可共用刚核实的余额。余额过期、手动刷新这两页或点击「刷新全部」时调用 `fetchAccountInfo`，同一批次只读一次。账户编号不匹配时保留上次的金额并停止涉及余额的查询。

| 名称 | 工具 | 方法 | 返回内容与范围 |
| --- | --- | --- | --- |
| `records` | 最近牌谱 | `fetchGameRecordList` | 前 30 场中的本人结算。按本人座位定位最终顺位，含场次、点数、段位分和牌谱 ID。巅峰赛另可返回赛季 `peak_season_id`、类别 `peak_category` 及本人结算前后 `origin_mr`、`final_mr`，零值省略。缺少有效结算的记录计入 `excluded`。 |
| `stats` | 段位战绩 | `fetchAccountStatisticInfo` | 只传入登录回执中的本人编号。读取段位场全等级累计和月度表，分模式统计，不叠加各等级子表。 |
| `favorites` | 收藏牌谱 | `fetchCollectedGameRecordList` | 牌谱 ID、起止时间及收藏上限。可搜索编号和复制，不保留私人备注。 |
| `tasks` | 每日任务 | `fetchDailyTask` | 计数、达成、失败和领奖标记。已知任务附目标与铜币奖励，汇总达成且尚未领取的已知奖励。 |
| `bag` | 仓库 | `fetchBagInfo` | 有正数量的物品、编号、名称和类别。支持按名称或编号搜索。 |
| `shop` | 杂货屋 | `fetchShopInfo` | 先核对杂货屋商品表指纹，列出商品、单价、剩余件数，以及是否属于自动购买范围。 |
| `characters` | 雀士 | `fetchCharacterInfo` | 当前雀士、当前装扮编号 `skin_id`、持有装扮列表 `skins`、羁绊、经验、契约、送礼次数与上限。配音、生日和喜好来自内置公开资料。 |
| `achievements` | 成就 | `fetchAchievement` | 仅列已达成的成就，按时间倒序排列。 |
| `mail` | 邮件 | `fetchMailInfo` | 邮件总数和未领取附件的栏数、创建与到期时间。不保留标题、正文或附件内容。 |
| `friends` | 友人 | `fetchFriendList` | 名额、在线、对局中及状态可用人数，不保留名单、备注或友人对局编号。 |
| `revive` | 复活币 | `fetchReviveCoinInfo`、`fetchGamingInfo` | 每批次核实一次对局状态。已启用自动购买且需要核算礼物额度时还会查询 `fetchServerTime`，不下单。 |
| `month` | 月卡 | `fetchMonthTicketInfo`、`fetchServerTime` | 开运御守有效期和本游戏日领取状态。有有效期时读取服务器时间。 |

## 如何读结果

- 顶层的 `balance`、`four`、`three`、`playing` 反映本批次读取的状态。`game_known` 为 `false` 时不能认定已离开对局。`stale` 为 `true` 的段位仅供查看。`results` 按指定顺序返回各项的 `tool` 和 `checked` 时间戳。成功项含 `data`，失败项含 `error`。以 `_unix` 结尾的时间以秒计，窗口按本机时区显示。
- 对局页先取同一批最近记录，再筛选三麻或四麻。平均顺位按有效对局计算。一位率为一位场数除以有效场数。牌谱的 `grading_score` 保留协议原始有符号数值，魂天分在窗口换算为小数显示。
- 段位战绩由服务器单独汇总。立直率与副露率以该模式总局数为分母。缺少分母或顺位合计与场数不符时用「—」表示无法计算。
- 窗口逐项显示结果，查询中可以先打开已完成的工具。取消后保留已返回的结果，未完成的工具保持上次查询状态。普通单项错误不影响后续查询。连接中断或用户取消后不再发送其余请求，不自动重登。
- 整组查询最长 75 秒。命令行在任一项失败时保留已有 JSON，向标准错误输出提示并返回非零退出码。未登录、参数错误或锁冲突时没有结果对象。
- 查询、验证、立即执行和定时任务共用账户锁。同一时刻只能有一项执行。关闭窗口会取消未完成的读取并等待锁释放。查询不会推进定时日期、写入领取历史或开启系统任务。

## 物品与礼物图标

「帮助」中的「缓存图标」和命令行 `--cache-art` 都只处理固定的 76 张物品、货币和礼物图标，去重后约 2 MiB。核对本机文件后只下载缺少或校验失败的图标，可暂停后继续。此操作无需登录，不会发送游戏凭据、持有物品或查询结果。社区图站能够看到请求和 IP 地址。

图标清单参考社区 [Mahjong Soul Data 物品图鉴](https://vg-mjg.github.io/MajsoulData/chs/items/)。`catalog/artwork.json` 固定了图片相对路径与 SHA-256。图片来自 `files.riichi.moe`。程序只接受物品目录内的 PNG，拒绝重定向、超出限制或校验不符的内容。启动、查询、搜索和领取都不访问图站。

「雀士」只列出账号已拥有的雀士，支持按名称、编号、配音和喜好搜索。v0.6.0 移除了离线图鉴和装扮预览，不下载头像或装扮。旧版缓存中的装扮文件会留在本机。

## SDK 与领取操作

登录、网关、版本检查、消息收发和协议解析由 SDK 负责。助手保留本机凭据存储、页面缓存、中文名称与价格表、定时计划和领取条件。升级协议时在 `go.mod` 锁定经过验证的 SDK 提交，运行 `go mod tidy` 并复查杂货屋商品表指纹。离线运行 `go test ./...` 可验证查询输出、缓存、领取条件和异常中止流程。

月卡按[已核对的月卡配置](https://github.com/4n3u/MajsoulData/blob/6fd3db7c667eed336aa8572f29d4ce6e3c43b37c/data/tables/mall/month_ticket.json)验证资源编号 `100001` 和每日 60 辉玉。查询状态可以省略商品编号。若领取时间不在两次服务器时间之间，或领取内容、有效期不符，助手会暂停后续操作。页面以服务器时间加查询后的经过时间判断是否跨过北京时间 05:00。

`--status` 只查询余额与复活币。首页「立即执行」和定时任务通过 SDK 单独授权 `gainReviveCoin`，开启自动购买时再授权 `buyFromZHP`，开启月卡顺领时再授权 `payMonthTicket`，开启邮件领取时再授权 `takeAttachmentFromMail`。每次写入前，手动执行会检查账户和已保存的设置，定时任务会复查定时开关。收到成功回执后，在同一连接依次查询 `fetchReviveCoinInfo`、`fetchGamingInfo` 和 `fetchAccountInfo`，以便将核对期间收到的铜币变动计入余额。核验失败或断线时停止，不重新登录或自动重发交易。

复活币的只读接口 `fetchReviveCoinInfo` 只返回是否领过。领取接口 `gainReviveCoin` 明确返回 2001 表示今日已领，2002 表示游戏内余额不满足条件。2002 会使相互矛盾的余额失效，运行记录会标明未领。两种情况都不重发，也不会计为本次领到 18,000 铜币。其他接口的同号错误、未知拒绝和断线仍按失败处理。含义可对照 4.0.52 [错误码表](https://github.com/4n3u/MajsoulData/blob/f7d800bbbad6787b231932a5b9df5f019b0d9471/data/tables/info/error.json)及[中文提示](https://github.com/4n3u/MajsoulData/blob/f7d800bbbad6787b231932a5b9df5f019b0d9471/raw/lua/LuaByte/Lua/Excels/Langs/info_error_chs.lua)。

## 数据与来源

验证成功后，邮箱和可重复用于登录的密码摘要保存在当前用户的 `majsoul-assistant` 配置目录。Windows 使用当前用户的 DPAPI，macOS 和 Linux 使用当前用户可读写的本地文件。请把 `desktop-login` 视同登录凭据，不要发送给他人或提交到仓库。

登录和查询本人余额会更新本机账户摘要，含昵称、头像编号、余额、段位、登录时的对局状态和更新时间。复活币领取标记及其查询时间单独保存，只有核实领取状态后才更新。其他工具结果只存在当前窗口内，更换账户后清空。命令行不会返回邮箱、密码摘要、登录令牌或账户编号。牌谱编号仍可能关联个人对局，分享前请检查终端输出与剪贴板。

开启自动领取邮件附件后，助手在本机按账户记录尚未确认的领取请求，只保存用于去重的摘要，不记录邮件正文、标题、附件内容或原始邮件编号。复查时，邮件消失或附件为空都不能证明领取成功。未确认的请求不会自动重发。

助手在本机按账户分别保存礼物额度。文件名使用账户编号的哈希前缀，内容只有服务器核对时间、当天已花金额和待核实金额。手动与定时共用每日 150,000 铜币上限，用 `fetchServerTime` 核实游戏日。只统计这台设备上当前系统用户通过本助手的购买，不统计游戏客户端或其他设备的消费。

版本和协议字段按[官方 WebGL 客户端](https://game.maj-soul.com/1/index.html)的 `4.0.52` 包、`0.16.306` 资源核对。协议对照包括[本版协议快照](https://github.com/4n3u/MajsoulData/blob/6fd3db7c667eed336aa8572f29d4ce6e3c43b37c/data/protocol/schema.json)和[社区协议定义](https://raw.githubusercontent.com/shinkuan/Akagi/v3/src/bridge/majsoul/proto/liqi.proto)。结算顺序与点数字段参考[牌谱字段说明](https://wikiwiki.jp/majsoul-api/%E7%89%8C%E8%AD%9C%E3%82%92%E8%AA%AD%E3%82%80%E3%81%AB%E3%82%83)。

`internal/desktop/catalog/` 随程序内置[公开配置表](https://github.com/4n3u/MajsoulData/tree/95c6efe53511baea8d2dbabcc2a7781759c7f45e/data/tables)中所需的显示信息，含物品、角色、成就、段位、房间、每日目标及商品。未收录的名称保留编号。程序运行时不向上述资料站发送账户或查询信息。

`4.0.52` 资源 `0.16.306` 的[杂货屋表](https://github.com/4n3u/MajsoulData/blob/6fd3db7c667eed336aa8572f29d4ce6e3c43b37c/data/tables/shops/zhp_goods.json)已逐项核对 24 个商品编号、物品编号、币种、价格及限购量。蓝色按商品编号 12、10、14、16、9、11、13、15 排序，每件 75,000 铜币，每种限购 2 件。绿色按 4、2、6、8、1、3、5、7 排序，每件 15,000 铜币，每种限购 4 件。开启自动购买礼物后先蓝后绿，每款先买到库存、额度或余额不足。命令行的 `auto_gift` 表示该商品属于支持的礼物，`verified_stock` 合计两色库存。`eligible_without_buying` 始终表示直接领取资格。[官方 DXT 指纹](https://game.maj-soul.com/assetbundles/DXT/bundle_hash.txt)变化时，SDK 单独核对杂货屋商品表。原表内容不变时沿用已核对的价格和限购量，购买前仍查询实际库存。表内任何字节变化都会暂停购买，需复核后才能恢复。寻觅商店是独立接口，桌面版未开放寻觅或寻觅商店购买。
