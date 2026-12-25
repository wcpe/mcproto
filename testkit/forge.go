package testkit

// FML3 握手服务端侧：构造请求与验证应答。
// 格式与 modproto 客户端侧互为对端——双方独立实现同一格式，
// 一致即为交叉验证（而不是自证）。

// buildForgeModListRequest 构造 login_plugin_request：
// id 0x04 + messageId varint + channel "fml:loginwrapper" +
// wrapper(resloc fml:handshake + varint index + S2CModList body)
func buildForgeModListRequest() []byte {
	var ml []byte
	ml = append(ml, 1)       // SimpleChannel 鉴别符：S2CModList=1
	ml = appendVarint(ml, 2) // mods count
	for _, m := range []string{"minecraft", "forge"} {
		ml = appendVarint(ml, len(m))
		ml = append(ml, m...)
	}
	ml = appendVarint(ml, 1) // channels count
	ch := "fml:handshake"
	ml = appendVarint(ml, len(ch))
	ml = append(ml, ch...)
	ml = appendVarint(ml, len("FML3"))
	ml = append(ml, "FML3"...)
	ml = appendVarint(ml, 1) // registries count
	rg := "minecraft:block"
	ml = appendVarint(ml, len(rg))
	ml = append(ml, rg...)
	ml = appendVarint(ml, 0) // dataPackRegistries count 0（官方四段式格式）

	var wrap []byte
	wrap = appendVarint(wrap, len(ch))
	wrap = append(wrap, ch...)
	wrap = appendVarint(wrap, len(ml))
	wrap = append(wrap, ml...)

	fc := "fml:loginwrapper"
	pkt := []byte{0x04}
	pkt = appendVarint(pkt, 1) // messageId
	pkt = appendVarint(pkt, len(fc))
	pkt = append(pkt, fc...)
	pkt = append(pkt, wrap...)
	return pkt
}

// ValidateForgeReply 验证客户端 login_plugin_response：
// successful=true、wrapper 目标通道 fml:handshake、modlist reply 非空。
// 返回 (pass, 人类可读诊断)。
func ValidateForgeReply(resp []byte) (bool, string) {
	if len(resp) < 4 {
		return false, "应答过短"
	}
	if resp[0] != 0x02 {
		return false, "非 login_plugin_response 包"
	}
	off := 2 // id + messageId（小值各一字节 varint）
	if resp[off] == 0 {
		return false, "successful=false（客户端不理解握手）"
	}
	off++
	data := resp[off:]
	if len(data) < 5 {
		return false, "包裹过短"
	}
	slen := int(data[0])
	off2 := 1 + slen
	if len(data) < off2+1 {
		return false, "包裹截断"
	}
	ch := string(data[1:off2])
	if ch != "fml:handshake" {
		return false, "目标通道错误: " + ch
	}
	bodyLen, bodyN := consumeVarint(data[off2:])
	if bodyN <= 0 || len(data) < off2+bodyN+bodyLen {
		return false, "包裹消息体截断"
	}
	body := data[off2+bodyN : off2+bodyN+bodyLen]
	if len(body) < 2 {
		return false, "modlist reply 过短"
	}
	if body[0] != 2 {
		return false, "应答鉴别符非 C2SModListReply(2)"
	}
	if body[1] == 0 {
		return false, "modlist reply 空 mods"
	}
	return true, "modlist reply 有效"
}
