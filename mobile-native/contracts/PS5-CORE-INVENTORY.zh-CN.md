# 现有 PS5 传输底层的独立复用盘点

只读检查来源为用户已有的 `D:/xcsaveps5rust`，没有修改源库，没有研究或改动密码算法、协议保护或数学基础。本盘点描述现有接口和构建事实，不代表新客户端已经迁移完整主机流程。

## 可复用的 Rust C ABI

源码 `native/xctransfer/Cargo.toml` 声明 `cdylib`、`staticlib`、`rlib`，依赖 Rust 标准库和已有常用库，不依赖 Flutter、Dart 或 Wails。Cargo 元数据版本 `0.1.0`、`publish=false`、许可字段为 `proprietary`，复用时保留用户原源码和声明。

`src/lib.rs` 导出 `xc_execute`、`xc_buffer_free`、`xc_string_free`、`xc_dispose`、`xc_version`、`xc_configure_timeout`。接口摘要见本目录 `xctransfer.h`。

`xc_execute` 是同步、可能阻塞的工作调用。连接、监听、收发、文件处理在工作线程执行；关闭与取消应有独立控制线程，避免等待在同一个被 RECEIVE/ACCEPT 占住的执行队列。请求带资源 ID，工作组取消沿用原有 group ID。不需要启动 sidecar 子进程或携带 Flutter 的 MethodChannel。

内存所有权以源码为准：成功缓冲区必须用返回的精确长度调用 `xc_buffer_free`；失败字符串调用 `xc_string_free`；`xc_version` 指向静态字符串，不能释放。旧 `docs/RUST-TRANSFER.zh-CN.md` 的示例注释错误地称版本字符串由调用方释放，应按 `src/lib.rs` 静态指针实现和 Dart 原有用法处理。

## 既有 wire 边界

请求是 `u8 opcode`，除 0、9 外随后为大端 `i64 resource ID`；整数大端，字符串和字节为 `i32 byte length + bytes`，字符串编码 UTF-8。请求上限 8 MiB，普通请求字符串上限 4096 字节。这里描述的是已建立的客户端库字段封装，不是新协议或保护算法。

| 操作 | 既有入口 | 原生宿主要做的事 |
| --- | --- | --- |
| 0 | hello | 仅检查已有库能响应 |
| 1 / 2 / 3 | connect / bind / accept | 传资源 ID、工作组与地址参数，工作线程等待 |
| 4 / 5 | existing handshake / initialize | 仅传递现有流程给出的参数，复用原库实现 |
| 6 / 7 | send / receive | 传原业务消息和接收结果，不在 UI 重做底层处理 |
| 8 / 9 | close / closeGroup | 控制线程关闭单个资源或整组任务 |
| 10 / 11 / 12 / 13 / 14 | pack / verify / stage / hash / serviceWorkspace | 传私有工作副本的路径描述符，磁盘文件由原库流式处理 |

精确字段顺序的既有权威调用位置为 `lib/src/native_transfer.dart` 中 `_Wire`、`NativeConnection`、`NativeListener`、`NativeSaveTasks`。这些 Dart 包装可以按原样字段语义改成 Kotlin/Swift，不需要把整个 Flutter 客户端放入新 App。

## 已有产物与检查

| 目标 | 原位置 | 字节 | SHA-256 |
| --- | --- | ---: | --- |
| Android arm64-v8a | `android/app/src/main/jniLibs/arm64-v8a/libxctransfer.so` | 876160 | 78e20b359b2a1eb84e30487e82116f0bf35da07ed29ff8d4591b49ce7df55dd1 |
| Android x86_64 | `android/app/src/main/jniLibs/x86_64/libxctransfer.so` | 976008 | 2d85707b71d670adc29823a08a1c653305ddb3a6cce7e8a7cd4320e9bad62b82 |

用当前已安装 NDK 的 `llvm-readelf` 独立读取 arm64 库：ELF64 / AArch64，四段 LOAD 的 alignment 均为 `0x4000`，动态依赖仅 `libdl.so`、`libm.so`、`libc.so`，六个 C 导出均存在。没有执行原库、没有连接真实主机，也没有重新跑原项目的协议/对拍测试。

Android 可通过小型 C/JNI shim 将 Kotlin 的 ByteArray 与 C ABI 连接。现有 `.so` 导出普通 C 函数，不是 `Java_*` JNI 命名符号，不能只写 Kotlin `external fun` 加 `System.loadLibrary` 就视为完成。

原构建脚本 `scripts/build_android_rust.py` 使用 `cargo ndk --platform 26 ... build --lib --release`，支持 arm64-v8a、armeabi-v7a、x86_64。应以源码锁文件和现有构建链验证后重建或固定现有产物的摘要。

iOS 目前未找到 xctransfer `.a`、`.dylib` 或 `.xcframework`；现有 Dart FFI 的 `supported` 只声明 Windows 和 Android。尽管 crate 有 `staticlib`，仍需在 Mac/Xcode 对 iOS target 构建、检查符号/依赖、打包 device/simulator slice 并真机验证。Android ELF 不能用于 iOS，现有 Flutter Apple 构建脚本也不构成该 Rust 库的 iOS 交付证据。

## 仍在客户端的高层业务

主机发现/设备身份、固件对应配对状态、用户选择、备份链接、传输消息编排、主机确认、错误重试，以及 SaveNexus 回传预约/回执仍主要位于 `lib/src/console_transfer.dart` 和 `console_upload.dart`。Android 旧壳还提供前台服务、通知、Wake/Wifi/Multicast locks、任务取消与端口中继等生命周期能力。

因此可以复用现有低层库来减少原生重写工作量，但仅打包 `.so` 或提供“设备”页面不等于发现、配对、下载和传回全部完成。高层流程必须由新客户端明确迁移和测试；未迁移项应在交付覆盖表中单独列出，不能静默丢掉或用模拟成功代替。
