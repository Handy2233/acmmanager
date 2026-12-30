# 平台图标来源

工作台使用以下网站图标标识题目、比赛和采集数据的来源。原始文件按字节保存在 [平台图标目录](../web/src/assets/platforms/)，未重新绘制、裁剪或转码。

| 平台 | 官网图标地址 | 项目文件 | 原始尺寸 |
| --- | --- | --- | --- |
| [洛谷](https://www.luogu.com.cn/) | [洛谷首页指定的站点图标](https://fecdn.luogu.com.cn/favicon.ico) | [luogu.ico](../web/src/assets/platforms/luogu.ico) | 32 × 32 |
| [牛客竞赛](https://ac.nowcoder.com/) | [牛客首页指定的站点图标](https://static.nowcoder.com/fe/file/images/nowpick/web/www-favicon.ico) | [nowcoder.ico](../web/src/assets/platforms/nowcoder.ico) | 32 × 32 |
| [Codeforces](https://codeforces.com/) | [Codeforces 静态站点的高清图标](https://sta.codeforces.com/s/81126/favicon-96x96.png) | [codeforces.png](../web/src/assets/platforms/codeforces.png) | 96 × 96 |

[牛客竞赛的图标地址](https://ac.nowcoder.com/favicon.ico) 跳转至 [牛客主站图标](https://www.nowcoder.com/favicon.ico)，核对时该文件与项目文件内容一致。Codeforces 的图标也与 [codeforces.org 静态站点的图标](https://codeforces.org/s/57016/favicon-96x96.png)一致。

[PlatformBadge 组件](../web/src/components/PlatformBadge.vue) 在构建时内嵌图标。浏览器显示图标时无需访问外站。VJudge、队内训练和未配置图标的平台继续使用文字缩写。
