// Copyright 2025 fatedier, fatedier@gmail.com
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package main

/*
#include <stdlib.h>

// ==================== Tunnel Event Types ====================
#define TUNNEL_EVENT_SUCCESS      1  // 隧道建立成功
#define TUNNEL_EVENT_FAILED       2  // 隧道建立失败
#define TUNNEL_EVENT_DISCONNECTED 3  // 隧道断开

// ==================== Tunnel Callback ====================
// Tunnel event callback function
//
// Parameters:
//   - event_type:   Event type (TUNNEL_EVENT_*)
//   - visitor_name: Visitor name defined in config, e.g., "ssh-visitor"
//   - visitor_type: Visitor type: "xtcp" / "stcp" / "sudp"
//   - message:      Event message (error info on failure, remote addr on success, reason on disconnect)
//
// Notes:
//   - Callback is invoked in worker thread, should return quickly
//   - All strings may become invalid after callback returns, copy immediately if needed
typedef void (*TunnelCallback)(
    int event_type,
    const char* visitor_name,
    const char* visitor_type,
    const char* message
);

// Helper function to invoke callback (cgo cannot call function pointers directly)
static inline void invokeTunnelCallback(TunnelCallback cb, int event_type,
    const char* visitor_name, const char* visitor_type, const char* message) {
    if (cb != NULL) {
        cb(event_type, visitor_name, visitor_type, message);
    }
}
*/
import "C"
import (
	"context"
	"fmt"
	"net"
	"os"
	"sync"
	"time"
	"unsafe"

	_ "github.com/fatedier/frp/assets/frpc"
	"github.com/fatedier/frp/client"
	"github.com/fatedier/frp/client/visitor"
	"github.com/fatedier/frp/pkg/config"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/fatedier/frp/pkg/util/log"
	"github.com/fatedier/frp/pkg/util/system"
	"github.com/fatedier/frp/pkg/util/version"
)

// Error codes
const (
	ErrSuccess           = 0
	ErrConfigLoad        = -1
	ErrServiceCreate     = -2
	ErrAlreadyRunning    = -3
	ErrNotRunning        = -4
	ErrInvalidParameter  = -5
	ErrServiceNotStarted = -6
)

// Service state
const (
	StateIdle    = 0
	StateRunning = 1
	StateStopped = 2
	StateError   = 3
)

// Tunnel event types (matching C defines)
const (
	TunnelEventSuccess      = 1
	TunnelEventFailed       = 2
	TunnelEventDisconnected = 3
)

var (
	mu         sync.RWMutex
	svr        *client.Service
	ctx        context.Context
	cancel     context.CancelFunc
	configPath string
	state      int = StateIdle
	lastError  string

	// Tunnel callback
	tunnelCallbackMu sync.RWMutex
	tunnelCallback   C.TunnelCallback
)

//export FrpcGetVersion
func FrpcGetVersion() *C.char {
	return C.CString(version.Full())
}

//export FrpcStart
func FrpcStart(configPathC *C.char) C.int {
	mu.Lock()
	defer mu.Unlock()

	if configPathC == nil {
		lastError = "config path is null"
		state = StateError
		return ErrInvalidParameter
	}

	// 如果服务已经在运行，返回错误
	if svr != nil && state == StateRunning {
		lastError = "service already running"
		return ErrAlreadyRunning
	}

	// 如果之前有服务，先清理
	if svr != nil {
		stopFrpcInternal()
	}

	configPath = C.GoString(configPathC)

	// 启用兼容模式
	system.EnableCompatibilityMode()

	// 加载配置
	var (
		svrCfg         *v1.ClientCommonConfig
		proxyCfgs      []v1.ProxyConfigurer
		visitorCfgs    []v1.VisitorConfigurer
		isLegacyFormat bool
		err            error
	)

	strictMode := false
	svrCfg, proxyCfgs, visitorCfgs, isLegacyFormat, err = config.LoadClientConfig(configPath, strictMode)
	if err != nil {
		lastError = fmt.Sprintf("load config failed: %v", err)
		state = StateError
		return ErrConfigLoad
	}
	if isLegacyFormat {
		fmt.Fprintf(os.Stderr, "WARNING: ini format is deprecated and will be removed in future version, please use yaml/json/toml format instead!\n")
	}

	// 自定义hosts映射已移至Python层处理（在生成TOML配置时完成）
	// Python层会：
	// 1. 读取 app_config.json 中的 custom_hosts 配置
	// 2. 如果启用，将 serverAddr 替换为对应IP
	// 3. 同时设置 transport.tls.serverName 为原始域名（用于TLS证书验证）

	// 初始化日志
	log.InitLogger(svrCfg.Log.To, svrCfg.Log.Level, int(svrCfg.Log.MaxDays), svrCfg.Log.DisablePrintColor)

	// 创建服务
	svr, err = client.NewService(client.ServiceOptions{
		Common:         svrCfg,
		ProxyCfgs:      proxyCfgs,
		VisitorCfgs:    visitorCfgs,
		ConfigFilePath: configPath,
	})
	if err != nil {
		lastError = fmt.Sprintf("create service failed: %v", err)
		state = StateError
		svr = nil
		return ErrServiceCreate
	}

	// 启动服务
	ctx, cancel = context.WithCancel(context.Background())

	go func() {
		// 设置运行状态
		mu.Lock()
		state = StateRunning
		mu.Unlock()

		// 运行服务（阻塞直到停止）
		runErr := svr.Run(ctx)

		// 服务停止后的处理
		mu.Lock()
		defer mu.Unlock()

		if runErr != nil && ctx.Err() == nil {
			// 非正常停止（非用户主动取消）
			lastError = fmt.Sprintf("service error: %v", runErr)
			state = StateError
		} else if state == StateRunning {
			// 正常停止
			state = StateStopped
		}
	}()

	// 等待服务启动完成
	time.Sleep(100 * time.Millisecond)

	lastError = ""
	return ErrSuccess
}

//export FrpcStop
func FrpcStop() {
	mu.Lock()
	defer mu.Unlock()
	stopFrpcInternal()
}

// stopFrpcInternal 内部停止函数，调用前必须持有锁
func stopFrpcInternal() {
	// 取消 context 触发服务停止
	if cancel != nil {
		cancel()
	}

	// 等待服务完全停止
	if svr != nil {
		// 给服务一些时间优雅关闭
		time.Sleep(200 * time.Millisecond)
		svr = nil
	}

	// 清理资源
	cancel = nil
	ctx = nil

	// 更新状态
	if state == StateRunning {
		state = StateStopped
	}
}

//export FrpcGetLastError
func FrpcGetLastError() *C.char {
	mu.RLock()
	defer mu.RUnlock()
	if lastError == "" {
		return nil
	}
	return C.CString(lastError)
}

//export FrpcGetState
func FrpcGetState() C.int {
	mu.RLock()
	defer mu.RUnlock()
	return C.int(state)
}

//export FrpcIsRunning
func FrpcIsRunning() C.int {
	mu.RLock()
	defer mu.RUnlock()
	if state == StateRunning && svr != nil {
		return 1
	}
	return 0
}

// FrpcCheckPort checks if a TCP port is connectable
// Returns: 1 if port is open, 0 if port is closed/timeout, -1 on error
//
//export FrpcCheckPort
func FrpcCheckPort(port C.int, timeoutMs C.int) C.int {
	if port <= 0 || port > 65535 {
		return -1
	}

	timeout := time.Duration(timeoutMs) * time.Millisecond
	if timeout <= 0 {
		timeout = 3000 * time.Millisecond
	}

	address := fmt.Sprintf("127.0.0.1:%d", int(port))
	conn, err := net.DialTimeout("tcp", address, timeout)
	if err != nil {
		return 0
	}
	conn.Close()
	return 1
}

// ==================== Tunnel Callback Functions ====================

// FrpcSetTunnelCallback sets the callback function for tunnel events.
// The callback will be invoked when a visitor tunnel is established, failed, or disconnected.
//
// Callback signature (C):
//
//	void callback(int event_type, const char* visitor_name, const char* visitor_type,
//	              const char* local_addr, const char* remote_addr, const char* extra_info)
//
// Event types:
//   - 1 (TUNNEL_EVENT_SUCCESS): Tunnel established successfully
//   - 2 (TUNNEL_EVENT_FAILED): Tunnel establishment failed
//   - 3 (TUNNEL_EVENT_DISCONNECTED): Tunnel disconnected
//
// extra_info is a JSON string containing detailed information about the event.
//
//export FrpcSetTunnelCallback
func FrpcSetTunnelCallback(callback C.TunnelCallback) {
	tunnelCallbackMu.Lock()
	defer tunnelCallbackMu.Unlock()
	tunnelCallback = callback

	// Register the callback handler to visitor package
	if callback != nil {
		visitor.SetTunnelCallback(tunnelCallbackHandler)
	} else {
		visitor.SetTunnelCallback(nil)
	}
}

// FrpcClearTunnelCallback clears the tunnel callback.
//
//export FrpcClearTunnelCallback
func FrpcClearTunnelCallback() {
	tunnelCallbackMu.Lock()
	defer tunnelCallbackMu.Unlock()
	tunnelCallback = nil
	visitor.SetTunnelCallback(nil)
}

// tunnelCallbackHandler is the internal handler that bridges Go and C callback
func tunnelCallbackHandler(event *visitor.TunnelEvent) {
	tunnelCallbackMu.RLock()
	cb := tunnelCallback
	tunnelCallbackMu.RUnlock()

	if cb == nil {
		return
	}

	// Convert to C strings
	visitorName := C.CString(event.VisitorName)
	visitorType := C.CString(event.VisitorType)
	message := C.CString(event.Message)

	// Invoke the C callback
	C.invokeTunnelCallback(cb, C.int(event.EventType),
		visitorName, visitorType, message)

	// Free C strings after callback returns
	C.free(unsafe.Pointer(visitorName))
	C.free(unsafe.Pointer(visitorType))
	C.free(unsafe.Pointer(message))
}

// 这个 main 函数是必需的，但在 DLL 中不会被调用
func main() {}
