# LVGL 渲染器

## NanoVG 图层和字形

- 产品构建的简单图层分块上限为一屏 RGBA，保留 LVGL 整组透明度。一级离屏层在宽高 128～1280 px 时按 320、640、1280 px 三档复用纹理宽度，视口仍按实际尺寸绘制，采样按纹理尺寸换算。更小、深层嵌套和超限图层按原尺寸分配。
- 字形图集随绘制单元延迟创建。512×512 单通道纹理和 CPU 镜像各占 256 KiB，使用 LVGL 字形缓存条目控制槽位回收。30×30 px 以内的位图使用带边距的槽位，图集满时或更大的字形使用原有独立纹理。仅对整数对齐、单位比例的正交变换合并同色字形，单批最多 64 个。缩放与非整数变换沿用 NanoVG 路径。
- 通过 FetchContent 顺序应用 nanovg-layers.patch 和 nanovg-atlas.patch。指定 HMI_LVGL_SOURCE 时必须使用已应用全部补丁的独立依赖目录。升级 LVGL 时复查纹理坐标和字形缓存释放顺序，并运行 hmi-corners-test 的透明度、裁剪、字形和圆角断言。


## 构建

参见 [构建说明](../../BUILD.md)。原生编译需要 CMake、GCC、pkg-config、libdrm-dev、libgbm-dev、libfreetype-dev、libwebp-dev、libgdk-pixbuf-2.0-dev、librsvg2-dev、libcairo2-dev 和 libglib2.0-dev。
