/*
 * Example C++ program demonstrating frpc DLL usage with RAII wrapper
 * 
 * Build with CMake:
 *   mkdir build && cd build
 *   cmake .. -G "Visual Studio 17 2022" -A x64
 *   cmake --build . --config Release
 */

#include <iostream>
#include <string>
#include <stdexcept>
#include <mutex>

#ifdef _WIN32
#include <windows.h>
#else
#include <dlfcn.h>
#endif

// ==================== Tunnel Event Types ====================
#define TUNNEL_EVENT_SUCCESS      1
#define TUNNEL_EVENT_FAILED       2
#define TUNNEL_EVENT_DISCONNECTED 3

// ==================== Constants ====================
#define FRPC_SUCCESS           0
#define FRPC_ERR_CONFIG_LOAD  -1
#define FRPC_ERR_SERVICE      -2
#define FRPC_ERR_RUNNING      -3
#define FRPC_ERR_NOT_RUNNING  -4
#define FRPC_ERR_INVALID_PARAM -5

#define FRPC_STATE_IDLE       0
#define FRPC_STATE_RUNNING    1
#define FRPC_STATE_STOPPED    2
#define FRPC_STATE_ERROR      3

// ==================== Function Types ====================
typedef void (*TunnelCallback)(int, const char*, const char*, const char*);
typedef char* (*FrpcGetVersionFunc)();
typedef int (*FrpcStartFunc)(char*);
typedef void (*FrpcStopFunc)();
typedef char* (*FrpcGetLastErrorFunc)();
typedef int (*FrpcGetStateFunc)();
typedef int (*FrpcIsRunningFunc)();
typedef void (*FrpcSetTunnelCallbackFunc)(TunnelCallback);
typedef void (*FrpcClearTunnelCallbackFunc)();

// ==================== DLL Loader ====================
class FrpcDll {
private:
#ifdef _WIN32
    HMODULE hDll = nullptr;
#else
    void* hDll = nullptr;
#endif

    template<typename T>
    T getProc(const char* name) {
#ifdef _WIN32
        return reinterpret_cast<T>(GetProcAddress(hDll, name));
#else
        return reinterpret_cast<T>(dlsym(hDll, name));
#endif
    }

public:
    FrpcGetVersionFunc GetVersion = nullptr;
    FrpcStartFunc Start = nullptr;
    FrpcStopFunc Stop = nullptr;
    FrpcGetLastErrorFunc GetLastError = nullptr;
    FrpcGetStateFunc GetState = nullptr;
    FrpcIsRunningFunc IsRunning = nullptr;
    FrpcSetTunnelCallbackFunc SetTunnelCallback = nullptr;
    FrpcClearTunnelCallbackFunc ClearTunnelCallback = nullptr;

    FrpcDll() {
#ifdef _WIN32
        hDll = LoadLibraryA("frpc.dll");
#else
        hDll = dlopen("libfrpc.so", RTLD_LAZY);
#endif
        if (!hDll) {
            throw std::runtime_error("Failed to load frpc.dll");
        }

        GetVersion = getProc<FrpcGetVersionFunc>("FrpcGetVersion");
        Start = getProc<FrpcStartFunc>("FrpcStart");
        Stop = getProc<FrpcStopFunc>("FrpcStop");
        GetLastError = getProc<FrpcGetLastErrorFunc>("FrpcGetLastError");
        GetState = getProc<FrpcGetStateFunc>("FrpcGetState");
        IsRunning = getProc<FrpcIsRunningFunc>("FrpcIsRunning");
        SetTunnelCallback = getProc<FrpcSetTunnelCallbackFunc>("FrpcSetTunnelCallback");
        ClearTunnelCallback = getProc<FrpcClearTunnelCallbackFunc>("FrpcClearTunnelCallback");

        if (!GetVersion || !Start || !Stop || !GetLastError || 
            !GetState || !IsRunning || !SetTunnelCallback || !ClearTunnelCallback) {
            throw std::runtime_error("Failed to load DLL functions");
        }
    }

    ~FrpcDll() {
        if (hDll) {
#ifdef _WIN32
            FreeLibrary(hDll);
#else
            dlclose(hDll);
#endif
        }
    }

    FrpcDll(const FrpcDll&) = delete;
    FrpcDll& operator=(const FrpcDll&) = delete;
};

// Global DLL instance
static FrpcDll* g_dll = nullptr;

// ==================== Tunnel Callback ====================
std::mutex g_callbackMutex;

const char* eventTypeToString(int eventType) {
    switch (eventType) {
        case TUNNEL_EVENT_SUCCESS:      return "SUCCESS";
        case TUNNEL_EVENT_FAILED:       return "FAILED";
        case TUNNEL_EVENT_DISCONNECTED: return "DISCONNECTED";
        default:                        return "UNKNOWN";
    }
}

void onTunnelEvent(int eventType, const char* visitorName, 
                   const char* visitorType, const char* message) {
    std::lock_guard<std::mutex> lock(g_callbackMutex);
    
    std::cout << "\n[Tunnel Event] " << eventTypeToString(eventType) << "\n";
    std::cout << "  Visitor: " << visitorName << " (" << visitorType << ")\n";
    std::cout << "  Message: " << message << "\n";
    std::cout << std::flush;
}

// ==================== RAII Service Wrapper ====================
class FrpcService {
private:
    FrpcDll& dll;

public:
    explicit FrpcService(FrpcDll& d, const std::string& configPath, bool enableCallback = true)
        : dll(d) {
        if (enableCallback) {
            dll.SetTunnelCallback(onTunnelEvent);
        }
        
        int ret = dll.Start(const_cast<char*>(configPath.c_str()));
        if (ret != FRPC_SUCCESS) {
            char* error = dll.GetLastError();
            std::string errorMsg = error ? error : "Unknown error";
            throw std::runtime_error("Failed to start frpc: " + errorMsg);
        }
    }
    
    ~FrpcService() {
        dll.Stop();
        dll.ClearTunnelCallback();
    }
    
    FrpcService(const FrpcService&) = delete;
    FrpcService& operator=(const FrpcService&) = delete;
    
    bool isRunning() const { return dll.IsRunning() != 0; }
    int getState() const { return dll.GetState(); }
    
    std::string getStateString() const {
        switch (getState()) {
            case FRPC_STATE_IDLE: return "IDLE";
            case FRPC_STATE_RUNNING: return "RUNNING";
            case FRPC_STATE_STOPPED: return "STOPPED";
            case FRPC_STATE_ERROR: return "ERROR";
            default: return "UNKNOWN";
        }
    }
};

// ==================== Main ====================
int main(int argc, char* argv[]) {
    std::cout << "=== FRP Client DLL C++ Example ===\n\n";

    try {
        // Load DLL
        FrpcDll dll;
        g_dll = &dll;

        // Print version
        char* version = dll.GetVersion();
        std::cout << "frpc version: " << (version ? version : "unknown") << "\n\n";

        if (argc < 2) {
            std::cerr << "Usage: " << argv[0] << " <config_file>\n";
            std::cerr << "\nExample:\n";
            std::cerr << "  " << argv[0] << " frpc.toml\n";
            return 1;
        }

        // Start service
        std::cout << "Starting frpc with config: " << argv[1] << "\n";
        std::cout << "Tunnel callback enabled - events will be printed here\n\n";
        
        FrpcService service(dll, argv[1], true);
        std::cout << "Service started successfully\n\n";

        std::cout << "Current state: " << service.getStateString() << "\n";
        std::cout << "Is running: " << (service.isRunning() ? "Yes" : "No") << "\n\n";

        std::cout << "Press Enter to stop...\n";
        std::cout << "(Tunnel events will be printed as they occur)\n\n";
        std::cin.get();

        std::cout << "\nStopping frpc...\n";
        
    } catch (const std::exception& e) {
        std::cerr << "Error: " << e.what() << "\n";
        return 1;
    }

    std::cout << "Service stopped\n";
    return 0;
}
