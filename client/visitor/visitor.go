// Copyright 2017 fatedier, fatedier@gmail.com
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

package visitor

import (
	"context"
	"net"
	"sync"

	v1 "github.com/fatedier/frp/pkg/config/v1"
	plugin "github.com/fatedier/frp/pkg/plugin/visitor"
	"github.com/fatedier/frp/pkg/transport"
	netpkg "github.com/fatedier/frp/pkg/util/net"
	"github.com/fatedier/frp/pkg/util/xlog"
	"github.com/fatedier/frp/pkg/vnet"
)

// ==================== Tunnel Event Types ====================
const (
	TunnelEventSuccess      = 1 // 隧道建立成功
	TunnelEventFailed       = 2 // 隧道建立失败
	TunnelEventDisconnected = 3 // 隧道断开
)

// ==================== Visitor Types ====================
const (
	VisitorTypeXTCP = "xtcp"
	VisitorTypeSTCP = "stcp"
	VisitorTypeSUDP = "sudp"
)

// ==================== Failure Phases (Common) ====================
const (
	PhaseUnknown       = "unknown"         // 未知阶段
	PhaseConnectServer = "connect_server"  // 连接 frps 服务器失败
	PhaseHandshake     = "handshake"       // 握手/认证失败
	PhaseProxyNotFound = "proxy_not_found" // 目标 proxy 不存在
)

// ==================== XTCP Failure Phases ====================
const (
	PhaseXTCPPrecheck = "xtcp_precheck"  // PreCheck 失败 (proxy不存在等)
	PhaseXTCPPrepare  = "xtcp_prepare"   // STUN 探测 NAT 类型失败
	PhaseXTCPExchange = "xtcp_exchange"  // 交换 NAT 信息失败
	PhaseXTCPMakeHole = "xtcp_make_hole" // NAT 打洞失败
	PhaseXTCPInit     = "xtcp_init"      // 会话初始化失败
)

// ==================== STCP Failure Phases (Reserved) ====================
const (
	PhaseSTCPConnect = "stcp_connect" // 连接服务端失败
	PhaseSTCPAuth    = "stcp_auth"    // 认证失败
	PhaseSTCPRelay   = "stcp_relay"   // 中转建立失败
)

// ==================== SUDP Failure Phases (Reserved) ====================
const (
	PhaseSUDPBind    = "sudp_bind"    // UDP 端口绑定失败
	PhaseSUDPConnect = "sudp_connect" // 连接服务端失败
	PhaseSUDPRelay   = "sudp_relay"   // 中转建立失败
)

// ==================== Disconnect Reasons ====================
const (
	ReasonUserClose   = "user_close"   // 用户主动关闭
	ReasonRemoteClose = "remote_close" // 远端关闭
	ReasonTimeout     = "timeout"      // 超时
	ReasonError       = "error"        // 错误断开
)

// TunnelEvent contains information about a tunnel event
type TunnelEvent struct {
	EventType   int    `json:"event_type"`   // 事件类型: 1=成功, 2=失败, 3=断开
	VisitorName string `json:"visitor_name"` // Visitor 名称
	VisitorType string `json:"visitor_type"` // Visitor 类型: xtcp/stcp/sudp
	Message     string `json:"message"`      // 消息: 成功时为远程地址, 失败时为错误信息, 断开时为原因
}

// TunnelCallbackFunc is the callback function type for tunnel events
type TunnelCallbackFunc func(event *TunnelEvent)

var (
	tunnelCallbackMu   sync.RWMutex
	tunnelCallbackFunc TunnelCallbackFunc
)

// SetTunnelCallback sets the global tunnel callback function
func SetTunnelCallback(cb TunnelCallbackFunc) {
	tunnelCallbackMu.Lock()
	defer tunnelCallbackMu.Unlock()
	tunnelCallbackFunc = cb
}

// GetTunnelCallback returns the current tunnel callback function
func GetTunnelCallback() TunnelCallbackFunc {
	tunnelCallbackMu.RLock()
	defer tunnelCallbackMu.RUnlock()
	return tunnelCallbackFunc
}

// NotifyTunnelSuccess notifies a successful tunnel establishment
// message: remote address or success info
func NotifyTunnelSuccess(visitorName, visitorType, message string) {
	cb := GetTunnelCallback()
	if cb == nil {
		return
	}

	cb(&TunnelEvent{
		EventType:   TunnelEventSuccess,
		VisitorName: visitorName,
		VisitorType: visitorType,
		Message:     message,
	})
}

// NotifyTunnelFailed notifies a failed tunnel establishment
// message: error message (format: "phase: error")
func NotifyTunnelFailed(visitorName, visitorType, message string) {
	cb := GetTunnelCallback()
	if cb == nil {
		return
	}

	cb(&TunnelEvent{
		EventType:   TunnelEventFailed,
		VisitorName: visitorName,
		VisitorType: visitorType,
		Message:     message,
	})
}

// NotifyTunnelDisconnected notifies a tunnel disconnection
// message: disconnect reason
func NotifyTunnelDisconnected(visitorName, visitorType, message string) {
	cb := GetTunnelCallback()
	if cb == nil {
		return
	}

	cb(&TunnelEvent{
		EventType:   TunnelEventDisconnected,
		VisitorName: visitorName,
		VisitorType: visitorType,
		Message:     message,
	})
}

// Helper wraps some functions for visitor to use.
type Helper interface {
	// ConnectServer directly connects to the frp server.
	ConnectServer() (net.Conn, error)
	// TransferConn transfers the connection to another visitor.
	TransferConn(string, net.Conn) error
	// MsgTransporter returns the message transporter that is used to send and receive messages
	// to the frp server through the controller.
	MsgTransporter() transport.MessageTransporter
	// VNetController returns the vnet controller that is used to manage the virtual network.
	VNetController() *vnet.Controller
	// RunID returns the run id of current controller.
	RunID() string
}

// Visitor is used for forward traffics from local port tot remote service.
type Visitor interface {
	Run() error
	AcceptConn(conn net.Conn) error
	Close()
}

func NewVisitor(
	ctx context.Context,
	cfg v1.VisitorConfigurer,
	clientCfg *v1.ClientCommonConfig,
	helper Helper,
) (Visitor, error) {
	xl := xlog.FromContextSafe(ctx).Spawn().AppendPrefix(cfg.GetBaseConfig().Name)
	ctx = xlog.NewContext(ctx, xl)
	var visitor Visitor
	baseVisitor := BaseVisitor{
		clientCfg:  clientCfg,
		helper:     helper,
		ctx:        ctx,
		internalLn: netpkg.NewInternalListener(),
	}
	if cfg.GetBaseConfig().Plugin.Type != "" {
		p, err := plugin.Create(
			cfg.GetBaseConfig().Plugin.Type,
			plugin.PluginContext{
				Name:           cfg.GetBaseConfig().Name,
				Ctx:            ctx,
				VnetController: helper.VNetController(),
				HandleConn: func(conn net.Conn) {
					_ = baseVisitor.AcceptConn(conn)
				},
			},
			cfg.GetBaseConfig().Plugin.VisitorPluginOptions,
		)
		if err != nil {
			return nil, err
		}
		baseVisitor.plugin = p
	}
	switch cfg := cfg.(type) {
	case *v1.STCPVisitorConfig:
		visitor = &STCPVisitor{
			BaseVisitor: &baseVisitor,
			cfg:         cfg,
		}
	case *v1.XTCPVisitorConfig:
		visitor = &XTCPVisitor{
			BaseVisitor:   &baseVisitor,
			cfg:           cfg,
			startTunnelCh: make(chan struct{}),
		}
	case *v1.SUDPVisitorConfig:
		visitor = &SUDPVisitor{
			BaseVisitor:  &baseVisitor,
			cfg:          cfg,
			checkCloseCh: make(chan struct{}),
		}
	}
	return visitor, nil
}

type BaseVisitor struct {
	clientCfg  *v1.ClientCommonConfig
	helper     Helper
	l          net.Listener
	internalLn *netpkg.InternalListener
	plugin     plugin.Plugin

	mu  sync.RWMutex
	ctx context.Context
}

func (v *BaseVisitor) AcceptConn(conn net.Conn) error {
	return v.internalLn.PutConn(conn)
}

func (v *BaseVisitor) Close() {
	if v.l != nil {
		v.l.Close()
	}
	if v.internalLn != nil {
		v.internalLn.Close()
	}
	if v.plugin != nil {
		v.plugin.Close()
	}
}
