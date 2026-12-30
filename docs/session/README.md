---
slug: /session
sidebar_label: 会话与加载器
sidebar_position: 1
---

# 本机会话与加载器

此示例用一个进程运行客户端与回环测试服。客户端完成离线登录、配置和一次 `custom_payload` 写入。测试服通过独立的上行帧回调读取第一条 play 消息，验证连接已经进入预期阶段。

## 运行示例

沿用 [README](../../README.md) 的模块和固定版本，用下面的程序替换 `main.go`，然后执行 `go run .`。程序只监听系统分配的本机端口，结束时关闭连接和监听器。

```go
package main

import (
	"fmt"
	"net"
	"time"

	"github.com/wcpe/mcproto/session"
	"github.com/wcpe/mcproto/testkit"
	"github.com/wcpe/mcproto/version"
)

func main() {
	if err := run(); err != nil {
		panic(err)
	}
}

func run() error {
	frames := make(chan []byte, 1)
	server := &testkit.MockServer{
		Addr: "127.0.0.1:0", Configuration: true,
		OnServerboundFrame: func(_ net.Conn, frame []byte) {
			select {
			case frames <- append([]byte(nil), frame...):
			default:
			}
		},
	}
	if err := server.Listen(); err != nil {
		return err
	}
	defer server.Close()

	protocol, ok := version.Resolve("1.21.1")
	if !ok {
		return fmt.Errorf("不支持的协议版本")
	}
	reg, err := version.NewRegistry().Load(protocol)
	if err != nil {
		return err
	}
	addr := server.BoundAddr().(*net.TCPAddr)
	conn, err := session.Dial(addr.String(), 3*time.Second, 16)
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := conn.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return err
	}
	_, err = session.PerformHandshakeAndLogin(conn, session.LoginRequest{
		ProtocolVersion: protocol,
		Address:         "localhost",
		Port:            uint16(addr.Port),
		Username:        "DemoBot",
	})
	if err != nil {
		return err
	}
	vc := session.NewVersionedConn(conn, reg, protocol)
	if protocol >= 764 {
		if err := vc.SendClientInformation(4); err != nil {
			return err
		}
	}
	if err := session.TraverseConfiguration(conn, reg, protocol, nil); err != nil {
		return err
	}
	if err := vc.SendCustomPayload("test:sync", []byte{42}); err != nil {
		return err
	}

	select {
	case frame := <-frames:
		if len(frame) < 2 || string(frame[1:]) != "\x09test:sync\x2a" {
			return fmt.Errorf("上行帧内容不符")
		}
		fmt.Printf("protocol=%d play=% x\n", protocol, frame)
		return nil
	case <-time.After(3 * time.Second):
		return fmt.Errorf("未收到游戏阶段的消息")
	}
}
```

预期输出如下。回调提供的是去掉帧长度后的消息。第一字节是此版本的包 ID，`09` 是通道名长度，最后的 `2a` 是十进制 42。

```text
protocol=767 play=12 09 74 65 73 74 3a 73 79 6e 63 2a
```

把版本改为 `1.20.1` 再运行。此时协议为 763，`TraverseConfiguration` 直接返回，首字节变为 `0d`。示例只对这两组已知的单字节 ID 展示偏移。通用解码需要按 VarInt 读取包 ID，用当前状态和方向选择包表。更多跨版本断言见[测试用例](../../testkit/profile_test.go)。

## 从一次收发到持续在线

1. 从目标服务端配置确定游戏版本，复用版本注册表。拨号地址和握手中的主机名、端口应匹配部署方式。在线模式还需在 `LoginRequest.OnlineMode` 提供认证实现，按[安全政策](../../SECURITY.md)管理凭据。
2. 完成登录并处理相应的配置阶段。长连接需要清除示例的固定读截止时间，或按超时策略持续更新它。
3. 持续调用 `Conn.ReadPayload`，逐个把解帧后的消息交给 `VersionedConn.HandleFrame`，检查错误和返回的 `consumed`。处理未消费的业务包。构造注册表或连接对象本身不会启动读循环。
4. 处理断线和取消，停止写入并关闭连接。需要重连、世界状态或动作调度时可直接使用 [mcbot SDK](https://github.com/wcpe/mcbot/tree/main/bot)。

使用 `Conn.PendingWorldChange()` 识别校正之前的世界切换信号。代理切服可能复用同一条连接。参见[登录、重生与切服](lifecycle.md)，包含处理同批次重配置和后续游戏帧的读循环示例。

## 加载器画像

在建连前构造 `modproto.SimProfile` 并检查 `profile.Validate()` 返回的错误。协议号始终由游戏版本决定。各阶段只处理对应的消息。数据方向、应答义务、上限和重配置顺序见[插件消息与频道](plugin-messages.md)。

| 阶段 | 入口和注意事项 |
| --- | --- |
| login | Forge FML3 可在 `LoginRequest` 上设置 `AddressSuffix` 为 `"\x00FML3\x00"`，用 `modproto.LoginHandler(profile)` 响应登录插件请求 |
| configuration | 用 `session.ConfigHooks` 接入初始注册和消息处理。Fabric 累积注册与注销状态，NeoForge 按收到的配置消息协商。763 跳过整个阶段 |
| play | `modproto.PlayAnnounce(profile)` 给出有序的通道和数据对。对每一对 `p` 调用 `vc.SendCustomPayload(p[0], []byte(p[1]))` 并处理错误。Forge 后续请求还有独立的 play 协商状态 |

普通服画像验收应分别检查服务端观察到的品牌、注册通道及插件回包。若要宣称完成真实加载器握手，还需要对应版本的加载器服务端和协商证据。自定义 UI 协议的字段与业务判定由插件和调用方约定。
