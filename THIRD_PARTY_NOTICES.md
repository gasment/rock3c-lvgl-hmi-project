# 源码和外部资源

根目录 LICENSE 适用于项目作者按该许可发布的代码。带有独立许可、SPDX 标记或版权声明的文件保留相应条款。

| 组件 | 说明 |
| --- | --- |
| LVGL | 构建时获取。见 [LVGL 许可](licenses/LVGL.txt) 和 linux/lvgl-hmi 中的适配补丁。 |
| NanoVG | 见 [NanoVG](licenses/nanovg.txt) 和 [OpenGL 后端](licenses/nanovg_gl.txt) 的声明。 |
| js-yaml | Web 编辑器内置浏览器版依赖，见 [MIT 许可](backend/web/js-yaml-LICENSE.txt)。 |
| Linux 模块 | 显示、GPIO 等文件按各自的 SPDX 声明处理，见 [GPL 2.0](licenses/GPL-2.0.txt)。独立触控程序 linux/rock3c-touch.c 标记为 MIT。 |
| BGE-small-zh-v1.5 | 权重和词表另行获取，见 [来源和许可](tools/device_assistant/LICENSE-BGE.txt)。 |
| Go 依赖 | 版本见 [go.mod](go.mod)，校验值见 [go.sum](go.sum)。各依赖的许可随相应模块源代码提供。 |

离线日历由脚本读取香港天文台[公历与农历对照表](https://www.hko.gov.hk/tc/gts/time/conversion.htm)生成，使用及再分发请查阅[资料使用条款](https://www.hko.gov.hk/tc/appweb/applink.htm)。中文启动字体、板端用户素材、内核头文件、模型和工具链需另备。构建和分发时请核对所用版本的许可与署名要求。
