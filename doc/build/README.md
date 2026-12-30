# ROCK 3C LVGL HMI 源码构建

如果目标板、屏幕或系统镜像与原板不同，请先阅读[新板移植指南](../porting/README.md)，确认显示、触摸、GPIO 模块和模型依赖的处理方式。

目标平台为 ROCK 3C、Debian 12 ARM64、systemd。以下流程在 x86_64 Linux 或 Windows 的 WSL 中执行。所有命令从仓库根目录开始，建议在同一个 Bash 会话中按顺序运行。

| 目标 | 需要完成 | 默认输出 |
| --- | --- | --- |
| 开发机上编译网关、管理后台和布局编辑器 | 第 1、2 节 | `bin/hmi-gateway` |
| 单独交叉编译渲染器、启动画面与资源导入器 | 第 1 节的主机工具、第 3 节 | `bin/*-arm64` |
| 生成可安装的 ARM64 应用包 | 第 1、3、4、5 节，建议先跑第 2 节测试 | `bin/rock3c-lvgl-hmi_<版本>_arm64.deb` 和校验文件 |

应用包包含 GPIO 偏置内核模块。显示、触摸服务和 DSI 内核另行构建，日常修改应用无需重建这些组件。以下命令只在开发机生成文件，不会连接或更改目标板。

## 1. 准备主机和历表

推荐将仓库放在 WSL 的 Linux 文件系统，例如 `~/src/rock3c-lvgl-hmi-project`。交叉编译工具链需要保留符号链接和可执行权限。使用不含空格的路径，脚本保持 LF 换行。

在 Debian 或 Ubuntu 开发机安装基础工具。若环境已具备可跳过。

~~~sh
sudo apt-get update
sudo apt-get install -y build-essential cmake pkg-config binutils dpkg-dev \
  ca-certificates curl git patch python3 file
~~~

准备 [go.mod](../../go.mod) 要求的 Go 1.26 工具链。CMake 至少需要 3.18。已验证的组合为 Go 1.26.8 和 CMake 4.2.3。模型转换另需 Python 3.11，仅构建开发机网关时无需安装 RKNN 依赖。

~~~sh
uname -m
go version
cmake --version
python3 --version
test -f go.mod && test -f VERSION
mkdir -p .cache .local
export GOCACHE="$PWD/.cache/go-build"
export GOMODCACHE="$PWD/.cache/go-mod"
go mod download
~~~

**编译网关前必须生成离线日历。** 数据来源为[香港天文台公历与农历对照表](https://www.hko.gov.hk/tc/gts/time/conversion.htm)，使用前请查阅[资料使用条款](https://www.hko.gov.hk/tc/appweb/applink.htm)。以下两种方式任选其一。

- 联网构建运行 `python3 tools/calendar/generate.py --download`。原始文件默认缓存到 `.cache/caltest/HKO/`，中断后可重跑。
- 已有 `T1901c.txt` 至 `T2100c.txt` 共 200 份历表时，放入 `.cache/HKO/`，运行 `python3 tools/calendar/generate.py --cache .cache/HKO`。

两种方式都应生成 `backend/calendar/local_data.go`。该文件由脚本生成，仓库不保存副本。

## 2. 开发机网关与测试

管理后台和编辑器随 Go 网关嵌入。常规构建无需运行 npm。先生成测试所用的三份 HTML 页面，再执行测试和编译。

~~~sh
for n in 0 1 2; do python3 tests/p6/generate.py "$n"; done
go test ./...
go vet ./...
sh build.sh
file bin/hmi-gateway
~~~

[build.sh](../../build.sh) 使用当前主机架构并关闭 cgo。在 x86_64 上生成的程序供本机开发使用。完整 ARM64 打包会重新编译启用 cgo 和 OpenSSL 的网关。

可选的 LVGL 无屏回归按以下顺序执行。首次运行会下载并校验 LVGL 9.6.0。依赖私有资源或可选环境的测试可能跳过，检查详情可用 `go test -v ./...`。

~~~sh
sh tests/style-native.sh
sh tests/editor.sh
sh tests/p6/check.sh
sh tests/actions/check.sh
~~~

## 3. 交叉编译三个 ARM64 程序

首次运行 [准备脚本](../../tools/setup-arm64-toolchain.sh) 会按[依赖清单](../../tools/arm64-toolchain.packages)下载 Debian 软件包、验证 SHA-256、解出 GCC 12 和 sysroot，并编译一个 AArch64 小程序自检。无需在主机安装 ARM64 系统库。

~~~sh
sh tools/setup-arm64-toolchain.sh
~~~

已有兼容工具链时可跳过上一步，设置 `HMI_AARCH64_ROOT` 指向包含 `bin/hmi-aarch64-gcc` 和 `sysroot/` 的目录。**重新执行准备脚本会重建该目录下的 toolchain 和 sysroot**，请使用专用目录。

~~~sh
HMI_JOBS=8 sh linux/gateway/build-native-aarch64.sh
file bin/lvgl-status-arm64 bin/hmi-splash-arm64 bin/hmi-resource-import-arm64
~~~

三个文件均应显示为 ARM aarch64。[CMake 配置](../../linux/lvgl-hmi/CMakeLists.txt)会下载指定版本的 LVGL，验证散列并应用项目补丁。若设置 `HMI_LVGL_SOURCE`，应指向已应用全部项目补丁的独立 LVGL 源码目录。内存不足时将 `HMI_JOBS` 减至 2 或 4。

## 4. 补齐应用包所需的外部文件

| 输入 | 默认路径或推荐位置 | 要求 |
| --- | --- | --- |
| GPIO 内核头文件 | `.cache/headers-6.1.84-10-rk2410-nocsf/` | 从匹配的目标系统复制完整的 `/usr/src/linux-headers-6.1.84-10-rk2410-nocsf/`，保留隐藏文件、链接、scripts、.config 和 Module.symvers |
| 启动画面字体 | `.local/splash.ttf` | 自备可用于目标发行场景、包含中文字形的 TrueType 字体 |
| 预测模型 | `backend/ai/npu/forecast.rknn` | ARM64 cgo 编译时嵌入，路径固定 |
| 控制助手资源 | `.local/bge/deploy/` | 包含 encoder.rknn、tables.bin、vocab.txt、LICENSE-BGE.txt 和 SHA256SUMS |

**缺少模型时先完成[生成 RKNN 模型](models.md)，然后回到本节。** 即使板端不启用 NPU，当前打包脚本仍检查两套输入。已有可用的资源可直接放在表中位置。

以下命令使用推荐目录。需要复用其他位置的文件时，直接修改对应的绝对路径。建议在执行打包的同一终端中完成检查。

~~~sh
export HMI_GPIO_HEADERS="$PWD/.cache/headers-6.1.84-10-rk2410-nocsf"
export HMI_SPLASH_FONT="$PWD/.local/splash.ttf"
export HMI_ASSISTANT_MODELS="$PWD/.local/bge/deploy"
(
  set -eu
  test "$(cat "$HMI_GPIO_HEADERS/include/config/kernel.release")" = 6.1.84-10-rk2410-nocsf
  test -s "$HMI_GPIO_HEADERS/Module.symvers"
  test -s "$HMI_SPLASH_FONT"
  test -s backend/calendar/local_data.go
  test -s backend/ai/npu/forecast.rknn
  cd "$HMI_ASSISTANT_MODELS"
  sha256sum -c SHA256SUMS
)
~~~

内核头文件须和[模块构建脚本](../../linux/rock3c-gpio-bias/build.sh)的目标版本一致。入口变量指向含 `include/` 的目录。打包时会在临时副本中重建所需的内核主机工具。

## 5. 打包与验证

[打包脚本](../../linux/gateway/package.sh)从 [VERSION](../../VERSION) 的 `backend` 字段读取版本，构建 ARM64 网关、panel-link 和 GPIO 模块，装入第 3 节的原生程序与第 4 节的资源。同版本重跑会覆盖默认输出目录中的同名包。

~~~sh
sh linux/gateway/package.sh
version=$(sed -n 's/^backend=//p' VERSION)
pkg="rock3c-lvgl-hmi_${version}_arm64.deb"
(cd bin && sha256sum -c "$pkg.sha256")
dpkg-deb -f "bin/$pkg" Package Version Architecture
dpkg-deb -c "bin/$pkg" | grep -E 'hmi-gateway|rock3c-lvgl-hmi/bin/rock3c-lvgl-hmi|hmi_gpio_bias.ko'
~~~

校验结果应为 `OK`，包名为 `rock3c-lvgl-hmi`，架构为 `arm64`。如需进一步检查网关的 OpenSSL 动态依赖，可在开发机解包，确认输出含 `libcrypto.so.3`。

~~~sh
check_dir=$(mktemp -d "$PWD/.cache/check-package.XXXXXX")
dpkg-deb -x "bin/$pkg" "$check_dir"
readelf -d "$check_dir/opt/rock3c-lvgl-hmi/bin/hmi-gateway" | grep libcrypto.so.3
~~~

## 路径与故障排查

| 现象或需求 | 处理方法 |
| --- | --- |
| 下载固定版本 Debian 包失败 | 按依赖清单准备文件放入 `.cache/arm64-debs/`，或用 `HMI_AARCH64_DOWNLOADS` 指定缓存。可用 `HMI_DEBIAN_MIRROR` 指向包含对应 pool 路径的镜像，保留原校验值。 |
| Go 找不到离线历表，测试缺少 status 页面 | 分别检查第 1 节的历表生成和第 2 节的 HTML 生成。 |
| 找不到 openssl/evp.h | 检查交叉工具链 sysroot 下的 usr/include/openssl/evp.h。旧工具链需按当前清单重新准备。 |
| Missing .../encoder.rknn | 确认导出了 `HMI_ASSISTANT_MODELS`。未指定时脚本查找 `linux/gateway/device-assistant/`，源码库仅附带许可声明。 |
| 切换工具链或移动源码后 CMake 报路径冲突 | 将 `HMI_BUILD_DIR` 指向新的空目录，默认值为 `.cache/build-aarch64`。 |
| 保留多个调试版本 | 编译和打包时设置相同的 `HMI_NATIVE_DIR`，打包时另设 `HMI_PACKAGE_DIR`。两者默认均为 `bin`，按实际路径调整第 5 节校验命令。 |

发布前请核对[第三方资源说明](../../THIRD_PARTY_NOTICES.md)。不要把本地缓存、字体、模型、内核头文件和编译输出提交到源码仓库。
