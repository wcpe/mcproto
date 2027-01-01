package testkit

import (
	"bytes"
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/wcpe/mcproto/data"
	"github.com/wcpe/mcproto/session"
	"github.com/wcpe/mcproto/version"
)

type localJoin struct{ hash string }

func (a *localJoin) JoinServer(hash string) error { a.hash = hash; return nil }

// 客户端通过普通注册表接入，服务端独立组帧。比较密文切换后的首个 play 负载。
func TestAllStableLogins(t *testing.T) {
	if len(playProtocols) != len(data.Versions) {
		t.Fatal("测试对端与稳定清单不一致")
	}
	versions := version.NewRegistry()
	for _, p := range data.Versions {
		for _, encrypted := range []bool{false, true} {
			if encrypted && p >= 778 {
				continue
			} // 新式认证不使用旧验证器。
			t.Run(fmt.Sprintf("%d/encrypted=%t", p, encrypted), func(t *testing.T) {
				reg, err := versions.Load(p)
				if err != nil {
					t.Fatal(err)
				}
				ids, err := session.LoginIDsFromRegistry(reg, p)
				if err != nil {
					t.Fatal(err)
				}
				play, err := session.IDsFromRegistry(reg, p)
				if err != nil {
					t.Fatal(err)
				}
				want, ok := playProtocols[p]
				if !ok || play.ClientboundKeepalive != int32(want.keepAlive) || play.ServerboundKeepalive != int32(want.keepReply) {
					t.Fatal("心跳包号错误")
				}
				for dir, id := range map[string]byte{"toServer": want.payloadReply, "toClient": want.payload} {
					if got, ok := reg.PacketID("play", dir, "custom_payload"); !ok || got != int32(id) {
						t.Fatalf("%s 插件消息包号错误", dir)
					}
				}
				hash := make(chan string, 1)
				received := make(chan []byte, 1)
				s := &MockServer{Addr: "127.0.0.1:0", Configuration: true, KnownPacks: true, OnlineMode: encrypted,
					OnSessionJoin: func(h string) { hash <- h },
					OnServerboundFrame: func(_ net.Conn, pkt []byte) {
						select {
						case received <- pkt:
						default:
						}
					},
				}
				if err := s.Listen(); err != nil {
					t.Fatal(err)
				}
				defer s.Close()
				c, err := session.Dial(s.BoundAddr().String(), 3*time.Second, 16)
				if err != nil {
					t.Fatal(err)
				}
				defer c.Close()
				_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
				auth := &localJoin{}
				req := session.LoginRequest{ProtocolVersion: p, Address: "localhost", Username: "MatrixBot", PacketIDs: &ids}
				if encrypted {
					req.OnlineMode = auth
				}
				res, err := session.PerformHandshakeAndLogin(c, req)
				if err != nil || res.Username != "mockbot" {
					t.Fatalf("登录 %v %v", res, err)
				}
				if encrypted {
					select {
					case h := <-hash:
						if h == "" || h != auth.hash {
							t.Fatal("登录会话摘要不一致")
						}
					default:
						t.Fatal("未执行会话验证")
					}
				}
				if err := session.TraverseConfiguration(c, reg, p, nil); err != nil {
					t.Fatal(err)
				}
				handler := session.NewPlayHandler(c, play)
				ka := keepAliveFrame(p, 300)
				if consumed, err := handler.HandleFrame(ka); err != nil || !consumed {
					t.Fatalf("心跳 %v %v", consumed, err)
				}
				ka[0] = want.keepReply
				select {
				case got := <-received:
					if !bytes.Equal(got, ka) {
						t.Fatalf("回包 %x，期望 %x", got, ka)
					}
				case <-time.After(3 * time.Second):
					t.Fatal("没有心跳回包")
				}
			})
		}
	}
}
