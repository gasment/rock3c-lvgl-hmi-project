# ROCK 3C Qt HMI DSI 内核

正式镜像由 Radxa 6.1.84-10 对应的 e6d12a77c8bc0ea6decbd3e4604ec131d4032c30 构建。它使用原厂模块 ABI，包内提供独立的未压缩 ARM64 Image。显示系统部署脚本将这个镜像用于 ROCK 3C DSI，并保留同一设备树的原厂内核回退项以及 HDMI 启动项。实验镜像中的手动 debugfs 发包入口已移除。

独立显示系统见 [显示和触摸](../rock3c-system/README.md)。卸载本包时，由显示系统工具将配置中的正式镜像路径切回原厂镜像。

## 重建

准备对应源码、原厂内核头文件包内的 .config 和 Module.symvers，以及 GCC 12.2 ARM64 交叉编译器。运行 ./build.sh <源码目录> <构建输出目录> <原厂 .config> <原厂 Module.symvers>，即可应用补丁，构建、核对 ABI 并打包。
