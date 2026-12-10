# 桌面版验收

以下评分只针对本次首页、设置、帮助与标志的改版，不是仓库成熟度或发布质量评分。截图均为应用的 MyGo 渲染结果，使用虚拟账号。

| 检查项 | 自评 | 依据 |
| --- | --- | --- |
| 信息分工 | 2.0/2 | 首页集中账户、定时启停和下次领取；设置只剩时间与礼物；运行记录与下次领取在同一张卡；帮助只放使用说明和风险。 |
| 布局 | 1.8/2 | 600×580 明暗截图及 530×500 暗色随机时段截图；最小窗口帮助须滚动。 |
| 交互与反馈 | 1.9/2 | 测试覆盖切页、保存持久化、已保存提示、最小窗口保存栏、启停控件位置。 |
| 标志与包装 | 1.9/2 | 同源 SVG，Mac 新旧包签名通过，系统成功读取 Finder 图标；Windows EXE 资源可解码，Linux 窗口图标；后两者未在真机运行。 |
| 风险与边界 | 1.5/2 | 提供非官方说明、协议入口、会话下线提醒、定时和补跑说明；仅用模拟余额测试，不声称真实扣币结果。 |

本次自评 **9.1/10**。尚未做 Windows/Linux 真机验收，不等于可直接发布。

截图：[首页](screenshots/home.png) · [设置](screenshots/settings.png) · [帮助](screenshots/help.png) · [小窗口暗色设置](screenshots/settings-compact-dark.png)

复查：

```sh
go test -count=1 ./...
go vet ./...
bash scripts/build.sh
mkdir -p /tmp/majsoul-ui-preview
MAJSOUL_UI_PREVIEW_DIR=/tmp/majsoul-ui-preview go test ./internal/desktop -run TestDesktopPreview -count=1
```
