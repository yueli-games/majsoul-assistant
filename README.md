<img src="packaging/brand/ichihime.png" width="72" height="72" alt="">

# 雀魂领币

给雀魂国际中文服用的桌面小工具。到点检查雀豪账号能不能领复活币，能领就领。不开浏览器，也不用把密码交给第三方服务器。

[下载最新版](https://github.com/Yuelioi/majsoul-coins/releases/latest)

| 系统 | 下载哪个 |
| --- | --- |
| Windows 10/11（x64） | `windows-amd64.zip`，解压后打开 `majsoul-coins.exe` |
| macOS 12+（Apple 芯片） | `macos-arm64.zip`，解压后打开「雀魂领币」 |
| Linux（x64） | `linux-amd64.tar.gz`，解压后运行 `./majsoul-coins`；桌面需要 GTK 4.14+，定时需要 systemd 用户会话 |

Mac 包已做本地签名，未做苹果公证。Windows 包未做 Authenticode 签名。

## 怎么用

1. 在首页用游戏邮箱和密码验证一次。
2. 在「设置」选固定时间或每日随机时段，保存。
3. 回首页点「启用定时」。关掉 App 窗口也能运行，电脑需要开机、登录系统并联网。开了「当天补领」，错过时间当天还能补。

雀豪余额低于 **18,000** 才能领。自动买礼物默认关闭；打开后，每满 **15,000** 先买一件绿礼物，再领复活币。库存不够不会开始买。已经领过，或检查到还有对局，就跳过。

**打牌时别刷新。** 刷新和定时登录都可能让网页端下线。自动领币也可能触发账号限制；如果雀魂提示登录异常，先停用定时。

## 自己构建

需要 `go.mod` 指定的 Go 版本。从源码构建不需要 Node 或浏览器。

```sh
go test ./...
bash scripts/build.sh
```

普通构建输出到 `dist/`。维护者发版时推送 `vX.Y.Z` tag；GitHub Actions 跑测试，打包三个平台，生成 `SHA256SUMS.txt`，然后发布到该 tag。要在 Mac 上预打包并检查：`bash scripts/package-release.sh v0.1.1`，产物在 `release/`。

## 作者与授权

月离：[GitHub](https://github.com/Yuelioi) · [月离万事屋](https://www.yuelili.com/) · [B站](https://space.bilibili.com/4279370)

代码使用 [MIT](LICENSE)。发版用的一姬图标为同人绘制，见[图标说明](packaging/brand/NOTICE.md)。
