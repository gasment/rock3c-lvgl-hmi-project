# 生成 ARM64 打包所需的 RKNN 模型

[返回源码构建](README.md#4-补齐应用包所需的外部文件)

已有 `forecast.rknn` 和完整的控制助手部署目录时，直接按构建文档第 4 节检查即可。以下操作在 x86_64 Linux 或 WSL 开发机完成，目标为 RK3566。转换时无需连接目标板。

## 1. 准备 Python 环境

从仓库根目录执行。下方以已安装 Python 3.11 和 uv 为例，使用独立环境，PyTorch 选 CPU 版。若已有相同依赖的环境，可直接激活后进入第 2 节。

~~~sh
uv venv --python 3.11 .venv
. .venv/bin/activate
uv pip install 'torch==2.4.0+cpu' --index-url https://download.pytorch.org/whl/cpu
uv pip install rknn-toolkit2==2.3.0 onnx==1.16.2 onnxruntime==1.19.2 \
  numpy==1.26.4 scipy==1.13.1 opencv-python==4.10.0.84 \
  protobuf==4.25.4 setuptools==75.8.0
uv pip install transformers==4.46.3 tokenizers==0.20.3 \
  huggingface-hub==0.26.5 safetensors==0.4.5 regex==2024.11.6
python3 -c 'from rknn.api import RKNN; from transformers import BertModel; import torch, onnx, onnxruntime'
~~~

如导入 OpenCV 时缺少 `libGL.so.1` 或 `libgthread-2.0.so.0`，请在开发机补齐对应的 OpenGL 和 GLib 运行库。

## 2. 生成预测模型

[预测模型脚本](../../tools/ai2/forecast.py)在本机生成模拟序列，训练后先对照 ONNX Runtime 输出，再转换为 RKNN。数据不依赖用户的实体或历史记录。

~~~sh
python3 tools/ai2/forecast.py
test -s .cache/ai2/forecast/window.rknn &&
  cp .cache/ai2/forecast/window.rknn backend/ai/npu/forecast.rknn
~~~

最后一步会替换工作副本中同名的模型。ARM64 网关构建通过 Go 的 `embed` 读取此文件。

## 3. 准备控制助手权重

在仓库根目录执行 `mkdir -p .local/bge`，将 [BAAI/bge-small-zh-v1.5 指定修订](https://huggingface.co/BAAI/bge-small-zh-v1.5/tree/7999e1d3359715c523056ef9478215996d62a620) 的四个文件原样放到这个目录。

~~~text
.local/bge/
├── config.json
├── model.safetensors
├── tokenizer.json
└── vocab.txt
~~~

权重应为实际的模型文件。若散列不匹配，请检查是否下载了网页、Git LFS 指针或其他版本，词表需保留原始换行。脚本使用的 SHA-256 可在[编码器转换](../../tools/device_assistant/build.py)和[部署目录生成](../../tools/device_assistant/deploy.py)中核对。

## 4. 转换、校验并导出部署目录

这三个脚本会在当前目录生成中间文件。命令使用子 Shell 切入资源目录，完成后返回仓库根目录。前一步失败时停止，修复后再重跑。

~~~sh
root="$PWD"
(
  set -eu
  cd .local/bge
  export HF_HUB_OFFLINE=1 TRANSFORMERS_OFFLINE=1
  export OPENBLAS_NUM_THREADS=1 OMP_NUM_THREADS=2
  python3 "$root/tools/device_assistant/build.py"
  python3 "$root/tools/device_assistant/prepare.py"
  python3 "$root/tools/device_assistant/deploy.py"
  cd deploy
  sha256sum -c SHA256SUMS
)
~~~

`build.py` 生成 ONNX 与 RKNN 编码器，`prepare.py` 用合成语料比较 PyTorch 与 ONNX 结果并生成嵌入表，`deploy.py` 整理发布文件。确认以下四项校验均返回 `OK`。

~~~text
encoder.rknn
tables.bin
vocab.txt
LICENSE-BGE.txt
~~~

保留这四个文件以及同目录下的 `SHA256SUMS`。打包终端使用以下设置，随后返回[外部文件检查和打包](README.md#4-补齐应用包所需的外部文件)。

~~~sh
export HMI_ASSISTANT_MODELS="$PWD/.local/bge/deploy"
~~~

请将原始权重和转换结果保留在本地。发布包含模型的二进制包时一并核对[模型来源与许可](../../tools/device_assistant/LICENSE-BGE.txt)。
