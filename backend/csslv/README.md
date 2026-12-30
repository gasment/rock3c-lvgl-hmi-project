# P6 前置模块 · CSS 到 LVGL 9.6

## 编辑、保存与运行

浏览器在隔离的预览文档中编辑 HTML 和 CSS。以 `section[data-page]` 作为页面根，使用 border-box 盒模型。每个实际布局节点对应一个元素，层级、顺序、id 和 data-type 与布局 v3 一致。弹窗跟在普通容器之后。编辑器装饰元素不属于导出树。全局规则放在 layout.css，节点行内规则放在 style。现有 YAML 与页面业务数据保留。网关不执行浏览器脚本，不处理任意 HTML 字符串。

```js
import { styleProject, submitStyles, previewVariables } from "/editor/style-bridge.js";
const sync = previewVariables(previewDocument.documentElement);
sync(liveSnapshot);
const draft = styleProject(project, {home: homeSection}, stylesheet);
const {lvgl_styles} = await submitStyles(draft);
// 用户点击保存后
const {revision} = await submitStyles(draft, {save:true});
```

- 管理员 POST /api/styles/preview 只校验、转译并返回 lvgl_styles。PUT /api/layout 重新编译，不信任客户端提供的编译结果。失败返回 400，不修改布局或触发转场。版本冲突沿用 409。编译在网关锁外进行。
- layout.json 保留 layout 源和同一次写入的 lvgl_styles。后者包含 defaults 和 slots。每项明确 page、widget、state、property、type 和 value。变量项额外保留 expr 和 codec，保存时已验证的值用作运行时失败回退。静态项不在每次实体变化时重新转译。
- 订阅 /api/panel/bindings，使用 builtin=false 及所需页面。编译结果与手写 bindings 共用锚点。重复目标会拒绝保存。完整快照带数字路由 ID，此后只发送变化值。原生接口见 [style_native.h](../../linux/lvgl-hmi/style_native.h)。场景创建时调用 hmi_style_resolve 缓存路由，UI 线程调用 hmi_style_apply。百分比通过 _pct 路由使用 LV_PCT，颜色使用 lv_color_hex。Grid 轨道由 hmi_style_grid 转为 LV_GRID_FR 和像素数组，每条路由需保留独立存储直至样式释放。font_size 需由场景字体管理器按字号取得字体，再调用 hmi_style_font。测试使用默认字体验证指针接口，未验证实际字形或字号。
- 通用场景 已接入对象注册、字体选择和板端路由。指定 scene_page 时使用原生场景，内置 Status 仍只消费固定锚点。

## 示例

```css
:root { --accent: #1a80ff; --gap: 8px; }
[data-page="home"] .card {
  display: flex;
  flex-flow: column wrap;
  gap: var(--gap);
  padding: calc(var(--gap) * 2) 12px;
  background: linear-gradient(to right, #091321, var(--accent));
  border: 1px solid rgba(255,255,255,.25);
  border-radius: 16px;
}
.card > .title { color: var(--ink, #fff); text-align: center; }
.card:active { opacity: .7; }
```

```json
{"id":100,"target":{"page":"home","widget":"title","property":"text"},"mode":"css","type":"string","source":"var(--caption, 客厅)"}
```

全局优先级由高到低为设备自动化值、持久化 /api/css-variables、当前选中的分组、当前布局 :root 默认值。变量区分大小写，支持嵌套和回退。绑定可使用 mode=css、静态 var()、实体返回的 var()、JS 返回的 var()，公共计算变量也可使用。JS 内部计算可写 `[[[ return Number(helpers.css("var(--rate, 1)")) * 100; ]]]`。直接 color 锚点只含 RGB，透明度交由 CSS 声明自动拆分。变量名变更按 css:--name 索引唤醒，缺失名称同样记录。未接入浏览器临时菜单值及会话专属变量。保存时需要能解出有效样式值，可显式指定 var 回退。变量改变时需保持属性类型、单位和简写结构不变。

## 全局变量分组

```css
:root { --group-density: normal; }
:root[data-density="normal"]  { --space: 12px; --radius: 8px; }
:root[data-density="compact"] { --space: 6px;  --radius: 4px; }
```

动作 JS 用 `setCssGroup("density", "compact")` 选组，用 `cssVar("--group-density")` 读取当前选项。配色示例见 [Actions.md](../Actions.md)。组名以小写英文字母开头，后续可用小写字母、数字、下划线、连字符。选项可用大小写英文字母、数字、下划线、连字符。每组默认选中首次声明的选项，也可在全局 :root 指定默认值。已声明组的未知选项会使 JS 动作报错。允许先保存自动化，布局定义相应组后生效。

每个分组块只声明 CSS 自定义属性。不同组选项可独立切换，跨组重名会报错，组内不能写入 `--group-*`。同一组不同选项可复用变量名，切换时缺失的项回到 :root 或 var() 回退值。控件应为每个选项提供可用值。直接对单项做的运行时或持久化覆盖仍优先。切换只提交一个选择变量，统一绑定快照按变更和移除的变量唤醒依赖。

## 已实现的映射

| 类别 | 已支持的范围 |
| --- | --- |
| 选择器 | 标签、ID、类、属性、组合、分组、Cascadia 支持的结构伪类、行内样式、优先级、!important。末尾单个 active、hover、focus、focus-visible、checked、disabled 映射到 LVGL 状态 |
| 盒模型 | 宽高及 min/max、绝对定位 left/top、内外边距四值简写和各边、gap、row-gap、column-gap、display:none。尺寸支持 px，部分坐标与尺寸支持整数百分比 |
| 色彩 | CSS 命名色、transparent、3/4/6/8 位 HEX、RGB(A)、HSL(A) 等。背景、文本、描边、轮廓、阴影独立处理 alpha。双色线性渐变支持任意角度、方位关键词、百分比色标和独立透明度 |
| 装饰 | 统一或分角圆角、实线 border 和 outline、outline-offset、单外阴影、整体 opacity、normal/multiply/difference。阴影宽度和模糊核、混合模式最终效果依赖绘制后端，未确认像素一致性 |
| 文本 | 文字色、字号请求、字间距、水平对齐、下划线和删除线、文字描边色及宽度。文本继承依赖 LVGL 原生继承属性 |
| 布局 | Flex 方向、反向、换行、flow、grow 和三类对齐。显式 Grid 行列、像素与整数 fr、repeat(n,单轨道)、子项起始线与跨度、self 对齐。需要显式定位子项，不执行浏览器自动排布 |
| 变换及计算 | 单个 translate、scale 及其 X/Y 形式、rotate(deg)、双值原点。calc/min/max/clamp 仅支持单位兼容的表达式。原生像素取整，旋转为十分之一度，比例基准 256，透明度 0–255 |
| 样式过渡 | 颜色、双色渐变、透明度、图片切换和静态 SVG 着色。控件位移用 transform 配合 translate、translateX 或 translateY，绝对定位用 left、top。参见[位移过渡](../editor/dynamic-styles.md#位移过渡) |

## 兼容边界及授权

本表是编辑器支持范围，不表示任意网页 CSS 均可等价转换。只转换与实际布局元素匹配的声明，未匹配选择器不会生成属性。遇到不支持的有效声明时返回首个错误。样式表最多 256 KiB，展开后至多 4096 条声明、200 万次规则匹配、65536 个样式槽。动态列表按展开后的实际行数计入样式槽。场景的静态属性和动态路由还分别受各自的容量限制。单表达式最多 32 层展开和 256 次引用。

保存时，编译器分析 `background` 模板的返回分支。所有分支均返回明确的纯色字面量时，只动态更新颜色和透明度，并清除渐变方向。动态矩阵逐行保留方向覆盖。涉及 `var(...)`、动态表达式或渐变的返回值时保留完整的背景路由，避免主题变化或运行时切换渐变丢失色标。显式 `linear-gradient(...)` 的透明度由两个色标控制，背景整体透明度固定为 255。无需修改现有 YAML。

- 四角独立半径使用产品 NanoVG 扩展绘制，不增加控件。内阴影和多重阴影仍会明确拒绝。
- 浏览器特有滤镜和依赖实时参考尺寸的混合计算（如 calc(100% - 8px)）不能直接写成单个原生数值。用户允许后续逐项预览差异并手动选择有损转换。当前不执行栅格化、固定尺寸或静默丢弃。
- 本版尚未实现局部自定义属性、媒体查询、关键帧、复合变换、相对字体单位、字体族及字重、背景资源、三个及以上色标、径向和锥形渐变、完整 Grid/Flex 浏览器布局语义和多伪状态组合。其中部分可以继续通过 LVGL 资源、动画或渐变描述符实现，不能据此判断 LVGL 本身不支持。

## 外阴影与轮廓

可在容器属性填写「外阴影」「轮廓」「轮廓偏移」，在全局 CSS 写规则，或在容器 YAML 使用以下写法。

~~~yaml
style:
  border-radius: 12px
  box-shadow: '10px 10px 5px #888888'
  outline: '2px solid #168476'
  outline-offset: 3px
~~~

单外阴影直接写入 LVGL shadow_offset_x、shadow_offset_y、shadow_width、shadow_spread、shadow_color 和 shadow_opa。支持颜色前置或后置、负偏移、负扩展和分量变量。省略颜色或写 currentColor 时使用本对象的 color，未指定时回退黑色，暂不追溯祖先颜色。零模糊以 LVGL 最小宽度 1 近似，none 使用宽度 0 关闭。原生渐变核与浏览器并非逐像素一致。

## 测试

在项目根目录准备好依赖后，运行 `node tests/style-bridge.mjs`、`go test ./...`、`go vet ./...`、`sh tests/style-native.sh`。最后一项只在 .cache/style-native 解包独立的 LVGL 9.6 源码并构建软件后端。它把真实保存再读取后的绑定快照送到 C 原生接口，检查对象属性，并对 12 张卡片的 1、2、3 层工作负载做无屏对照。每组预热 10 帧、统计 120 帧，480×320 全量刷新，flush 仅通知完成。
