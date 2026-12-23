# OCR 资源与移植来源

生产识别实现为 Go；Python、NumPy、Pillow 和 OpenCV 仅用于离线生成固定参考数据。

- CxKitty 固定提交 `e02db4db5b385de7a77450685779be6055045c62`：[`cxapi/session.py`](https://github.com/MMitsuha/CxKitty/blob/e02db4db5b385de7a77450685779be6055045c62/cxapi/session.py) 的 `identify_captcha` 与 [`cxapi/captcha/image.py`](https://github.com/MMitsuha/CxKitty/blob/e02db4db5b385de7a77450685779be6055045c62/cxapi/captcha/image.py) 的滑块流程。文字流程、重试调度及滑块裁剪/匹配为该代码的 Go 移植，原项目采用 GPL-3.0，许可证副本见 `licenses/CxKitty.txt`。
- [ddddocr 1.4.11](https://pypi.org/project/ddddocr/1.4.11/)：默认分类模型 `common_old.onnx`、8210 项字符表、输入归一化和 CTC 解码。模型 SHA-256 为 `b1d5e1344954355b10b40632062b8a9def06bcc33229fb667274662bf31dcf3f`，与已有内嵌模型逐字节相同；字符表以 NUL 连接的 UTF-8 SHA-256 为 `638d18459f06663ad9c5239072fa4280dbdad40435329ea98f578ba3f5774bf2`。原项目 MIT，见 `licenses/ddddocr.txt`。
- [Pillow 10.2.0 Resample.c](https://github.com/python-pillow/Pillow/blob/10.2.0/src/libImaging/Resample.c)：模式 L 的 Lanczos 系数、22 位定点量化与逐遍舍入，移植于 `preprocess.go`。HPND 许可证及版权见 `licenses/Pillow.txt`。
- [OpenCV 4.9.0](https://github.com/opencv/opencv/tree/4.9.0/modules)：PNG 灰度解码、形态膨胀、外轮廓顺序、`TM_CCOEFF_NORMED` 数值边界。Apache-2.0，见 `licenses/OpenCV.txt`。Go 实现不加载 OpenCV。
- Runtime：Linux amd64 使用 `onnxruntime_linux_x64.so.1.32.0`，来自 [ONNX Runtime 1.32.0](https://pypi.org/project/onnxruntime/1.32.0/) 的 `onnxruntime-1.32.0-cp313-cp313-manylinux_2_28_x86_64.whl`，动态库 SHA-256 `6c1585d1bbf45b0712ea4a21b705c5fcb4ba04ff2e30f1fbf81a49faf658638f`。Windows amd64 使用 ONNX Runtime 1.20.1 的 `onnxruntime.dll`，SHA-256 `4cb41e89b8bf30578e1dd95e9c40292d61974a4bfcd666409302c4f0c5aa8ce0`。macOS amd64 使用 `libonnxruntime.dylib`，SHA-256 `2d2306de2ea691044b0afa552d1b8ffb0e51baee3172d0988be587f0b68f27a0`；macOS arm64 使用 `libonnxruntime.dylib`，SHA-256 `530cdb5a0de774677d369a83ec8912b0242e9769acd12d34b61412ee6ae368ae`。Windows 和 macOS Runtime 均来自 [Microsoft.ML.OnnxRuntime 1.20.1](https://www.nuget.org/packages/Microsoft.ML.OnnxRuntime/1.20.1)。Go 绑定 `github.com/yalue/onnxruntime_go v1.38.0` 使用 ORT C API 31。许可证和第三方声明见 `licenses/ONNXRuntime.txt` 和 `licenses/ONNXRuntime-ThirdPartyNotices.txt`。

Runtime 首次文字识别时初始化，只写入每个进程独立的临时目录，加载后删除临时副本。共享 Session 串行使用。当前内置目标为 Linux amd64、Windows amd64、macOS amd64 和 macOS arm64。Linux arm64、Windows arm64 以及未启用 CGO 的构建仍返回诊断错误。

`testdata/generate.py` 仅提取并执行固定版本 CxKitty 的纯图片函数，不导入会话、账号或远端请求代码。`testdata/requirements.txt` 锁定参考版本，生成中间灰度图、膨胀图、缩放图、float32 张量和识别文本；常规 Go 测试直接读取这些资源。合成字形使用 Debian DejaVuSans，生成时的最终 PNG 已固定入库。

滑块协议的第二份证据为学习通公开 [`load.min.js`](https://captcha.chaoxing.com/load.min.js)（2026-10-17 核对）：`IMAGE_VERIFY_TAG` 根据验证码 ID、类型、时间及 UUID 计算，取图与校验均把该值写入 `iv`。文字验证码的取图和校验端点亦见已有参考页面 `.workspace/yatori-go-core/examples/学习通验证码页面.html`，不存在取图失败后改用章节验证码端点的逻辑。
