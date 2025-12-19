# FRP Client DLL

将 FRP 客户端编译为 Windows DLL，提供简洁的 C API 用于集成到其他应用程序。

**生产环境就绪** - 经过优化的 Release 编译，包含完整错误处理和资源管理。

## 安装

### 目录结构

**重要**: 将此文件夹放置到 FRP 项目的 `pkg/sdk/` 目录下：

```
frp/
├── pkg/
│   └── sdk/
│       └── dll/          # <- 将此文件夹放在这里
│           ├── frpc_dll.go
│           ├── frpc.h
│           ├── build.ps1
│           ├── README.md
│           ├── examples/
│           └── test/
└── ...
```

**注意**: 
- 不需要修改 FRP 项目的任何其他文件
- 所有编译工作都在 `dll` 文件夹内完成

### 编译

进入 `dll` 目录后执行：

```powershell
# 方法 1: 使用构建脚本 (推荐)
.\build.ps1

# 方法 2: 手动编译
$env:CGO_ENABLED="1"
$env:GOOS="windows" 
$env:GOARCH="amd64"
go build -buildmode=c-shared -o frpc.dll -ldflags="-s -w" -trimpath .
```

编译完成后会在当前目录生成：
- `frpc.dll` - 动态链接库 (约 15.8 MB)
- `frpc.h` - C 头文件

## 特性

- ✅ **轻量级**: Release 编译后仅 15.8 MB，优化去除调试符号
- ✅ **稳定可靠**: 完整的错误处理、资源清理和状态管理
- ✅ **线程安全**: 所有 API 函数使用互斥锁保护
- ✅ **简洁 API**: 仅 5 个核心函数，易于集成
- ✅ **多语言支持**: 提供 C、C++、Python 示例

## API 函数

### 错误码
```c
#define FRPC_SUCCESS            0   // 成功
#define FRPC_ERR_CONFIG_LOAD   -1   // 配置加载失败
#define FRPC_ERR_SERVICE_INIT  -2   // 服务初始化失败
#define FRPC_ERR_ALREADY_RUN   -3   // 服务已在运行
#define FRPC_ERR_NOT_RUNNING   -4   // 服务未运行
#define FRPC_ERR_INVALID_PARAM -5   // 无效参数
#define FRPC_ERR_NOT_STARTED   -6   // 服务未启动
```

### 状态码
```c
#define FRPC_STATE_IDLE    0   // 空闲
#define FRPC_STATE_RUNNING 1   // 运行中
#define FRPC_STATE_STOPPED 2   // 已停止
#define FRPC_STATE_ERROR   3   // 错误状态
```

### 函数说明

```c
// 启动 FRP 客户端
// 参数: configPath - 配置文件路径 (支持 TOML/YAML/JSON)
// 返回: FRPC_SUCCESS(0) 成功，负数为错误码
int FrpcStart(const char* configPath);

// 停止 FRP 客户端
// 说明: 优雅关闭，自动清理所有资源，可安全重复调用
void FrpcStop(void);

// 获取最后的错误信息
// 返回: 错误消息字符串指针，无错误时返回 NULL
//       返回的字符串由 DLL 管理，无需手动释放
char* FrpcGetLastError(void);

// 获取当前状态
// 返回: FRPC_STATE_* 状态码
int FrpcGetState(void);

// 检查是否运行中
// 返回: 1=运行中, 0=未运行
int FrpcIsRunning(void);
```

## 编译要求

- Windows 10/11
- Go 1.19 或更高版本
- GCC (MinGW-w64 或 MSYS2)

**编译选项说明:**
- `-buildmode=c-shared`: 生成 C 共享库 (DLL)
- `-ldflags="-s -w"`: 去除调试信息和符号表，减小文件大小
- `-trimpath`: 去除文件路径信息，提高安全性

## 使用示例

### C 语言
```c
#include "frpc.h"
#include <stdio.h>

int main() {
    // 启动服务
    int ret = FrpcStart("frpc.toml");
    if (ret != FRPC_SUCCESS) {
        char* error = FrpcGetLastError();
        printf("启动失败: %s\n", error);
        return 1;
    }
    
    printf("服务运行中...\n");
    
    // 检查状态
    while (FrpcIsRunning()) {
        Sleep(1000);
    }
    
    // 停止服务
    FrpcStop();
    return 0;
}
```

**编译:** `gcc -o myapp.exe myapp.c frpc.dll`

### C++ 语言
```cpp
#include "frpc.h"
#include <iostream>

// RAII 封装
class FrpcService {
public:
    explicit FrpcService(const std::string& config) {
        if (FrpcStart(config.c_str()) != FRPC_SUCCESS) {
            throw std::runtime_error(FrpcGetLastError());
        }
    }
    ~FrpcService() { FrpcStop(); }
    
    bool isRunning() const { return FrpcIsRunning(); }
};

int main() {
    try {
        FrpcService service("frpc.toml");
        std::cout << "服务运行中\n";
        // 服务会在析构时自动停止
    } catch (const std::exception& e) {
        std::cerr << "错误: " << e.what() << "\n";
        return 1;
    }
    return 0;
}
```

**编译:** `g++ -std=c++11 -o myapp.exe myapp.cpp frpc.dll`

### Python
```python
import ctypes

class FrpcDLL:
    def __init__(self, dll_path="frpc.dll"):
        self.dll = ctypes.CDLL(dll_path)
        self.dll.FrpcStart.argtypes = [ctypes.c_char_p]
        self.dll.FrpcStart.restype = ctypes.c_int
        self.dll.FrpcStop.argtypes = []
        self.dll.FrpcGetLastError.restype = ctypes.c_char_p
        
    def start(self, config):
        ret = self.dll.FrpcStart(config.encode('utf-8'))
        if ret != 0:
            error = self.dll.FrpcGetLastError()
            raise RuntimeError(error.decode('utf-8'))
    
    def stop(self):
        self.dll.FrpcStop()

# 使用
frpc = FrpcDLL()
frpc.start("frpc.toml")
print("服务运行中")
frpc.stop()
```

完整示例见 `examples/` 目录。

## 生产环境部署

### 最佳实践

1. **错误处理**: 始终检查 `FrpcStart()` 的返回值
2. **资源清理**: 程序退出前调用 `FrpcStop()`
3. **状态监控**: 定期检查 `FrpcGetState()` 和 `FrpcIsRunning()`
4. **配置验证**: 部署前验证配置文件的正确性

### 注意事项

- **线程安全**: 所有 API 可在多线程环境中安全调用
- **内存管理**: `FrpcGetLastError()` 返回的字符串由 DLL 管理，无需释放
- **单实例**: 同一进程中只能运行一个 FRP 客户端实例
- **配置文件**: 支持相对路径和绝对路径，推荐使用绝对路径

### 错误处理示例

```c
int ret = FrpcStart("frpc.toml");
switch (ret) {
    case FRPC_SUCCESS:
        printf("启动成功\n");
        break;
    case FRPC_ERR_CONFIG_LOAD:
        printf("配置文件错误: %s\n", FrpcGetLastError());
        break;
    case FRPC_ERR_ALREADY_RUN:
        printf("服务已在运行\n");
        break;
    default:
        printf("未知错误 (%d): %s\n", ret, FrpcGetLastError());
}
```

## 测试

### 基础功能测试
```powershell
# 编译基础测试
gcc -o test/simple_test.exe test/simple_test.c frpc.dll

# 运行测试
.\test\simple_test.exe
```

### 真实连接测试
```powershell
# 编译连接测试
gcc -o test/connection_test.exe test/connection_test.c frpc.dll

# 运行测试（需要有效的配置文件）
.\test\connection_test.exe path/to/frpc.toml
```

### 压力稳定性测试
```powershell
# 编译压力测试
gcc -o test/stress_test.exe test/stress_test.c frpc.dll

# 运行测试（重复启动停止 100 次）
.\test\stress_test.exe
```

**测试覆盖:**
- ✅ API 基础功能
- ✅ 错误处理
- ✅ 状态管理
- ✅ 资源清理
- ✅ 并发安全
- ✅ 稳定性验证

## 性能指标

- **DLL 大小**: 15.8 MB (Release 模式)
- **内存占用**: < 50 MB (运行时)
- **启动时间**: < 1 秒
- **稳定性**: 通过 100+ 次重复启停测试

## 故障排查

### 常见问题

**Q: `FrpcStart()` 返回 -1 (CONFIG_LOAD)**
- 检查配置文件路径是否正确
- 验证配置文件格式 (TOML/YAML/JSON)
- 查看 `FrpcGetLastError()` 获取详细信息

**Q: `FrpcStart()` 返回 -2 (SERVICE_INIT)**
- 检查网络连接
- 验证服务器地址和端口
- 确认认证信息正确

**Q: 状态显示 ERROR (3)**
- 调用 `FrpcGetLastError()` 查看错误详情
- 检查日志输出
- 验证配置文件中的代理设置

**Q: DLL 加载失败**
- 确保 frpc.dll 和 frpc.h 在同一目录
- 检查是否安装了 Visual C++ Redistributable
- 验证 DLL 架构与应用程序匹配 (x64)

## 版本信息

- **FRP 版本**: v0.65.0
- **目标平台**: Windows x64
- **Go 版本**: 1.19+
- **编译器**: GCC (MinGW-w64 / MSYS2)

## 许可证

Apache License 2.0 - 与 FRP 主项目相同
