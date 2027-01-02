package session

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/wcpe/mcproto/internal/wire"
	"github.com/wcpe/mcproto/profile"
	"github.com/wcpe/mcproto/schema"
)

// MessageKind 是客户端实际收到的消息展示类别。
type MessageKind string

const (
	// MessageChat 包括玩家聊天和服务端代发的聊天。
	MessageChat MessageKind = "chat"
	// MessageSystem 表示普通系统消息。
	MessageSystem MessageKind = "system"
	// MessageActionBar 包括独立动作栏包和系统消息的叠加显示。
	MessageActionBar MessageKind = "action_bar"
)

// Message 是 play 下行正文，不包含玩家标识、签名或聊天装饰中的发送者信息。
type Message struct {
	Kind   MessageKind
	Packet string
	Text   string
	// Literal 表示正文完全由字面文本及 extra 组成，未拼入翻译键或未知内容。
	Literal bool
	// Filtered 表示服务端指定了过滤规则。此时不返回正文或原始组件。
	Filtered bool
	// Component 仅在调用方要求时提供。新版 NBT 组件按结构转换为 JSON。
	Component json.RawMessage
}

var errInvalidMessage = errors.New("下行消息格式无效")

// DecodeMessage 解码 HandleFrame 返回的消息包名和已剥去包号的包体。
// 非消息包返回 false。消息必须完整消费，失败时不返回部分正文或底层输入。
func (v *VersionedConn) DecodeMessage(name string, body []byte, includeComponent bool) (Message, bool, error) {
	msg := Message{Packet: name}
	var field string
	switch name {
	case "chat":
		// 1.7–1.18 共用一类下行聊天，1.8 起才附送展示位置。
		msg.Kind, field = MessageChat, "message"
	case "player_chat":
		msg.Kind, field = MessageChat, "unsignedChatContent"
	case "profileless_chat":
		msg.Kind, field = MessageChat, "message"
	case "system_chat":
		msg.Kind, field = MessageSystem, "content"
	case "action_bar":
		msg.Kind, field = MessageActionBar, "text"
	default:
		return Message{}, false, nil
	}
	if v == nil || v.Reg == nil || len(body) == 0 || len(body) > 1<<20 {
		return Message{}, true, errInvalidMessage
	}
	ty, ok := v.Reg.PacketType("play", "toClient", name)
	if !ok {
		return Message{}, true, errInvalidMessage
	}
	// 通用 DecodeClientbound 容许返回部分字段，等待匹配不能采用残缺消息。
	r := wire.NewReader(body)
	values, err := schema.Read(v.Reg, ty, r, nil)
	fields, ok := values.(map[string]any)
	if err != nil || !ok || r.Err() != nil || r.Remaining() != 0 {
		return Message{}, true, errInvalidMessage
	}
	if name == "chat" {
		switch fields["position"] {
		case nil, int8(0):
		case int8(1):
			msg.Kind = MessageSystem
		case int8(2):
			msg.Kind = MessageActionBar
		default:
			return Message{}, true, errInvalidMessage
		}
	}
	if name == "system_chat" && v.Protocol == 759 {
		// 1.19 的 type 为聊天类型编号，1.19.1 起才使用叠加布尔值。
		if id, ok := fields["type"].(int32); !ok || id < 0 {
			return Message{}, true, errInvalidMessage
		} else if id == 2 {
			msg.Kind = MessageActionBar
		}
	} else if name == "system_chat" {
		overlay, ok := fields["isActionBar"].(bool)
		if !ok || body[len(body)-1] > 1 {
			return Message{}, true, errInvalidMessage
		}
		if overlay {
			msg.Kind = MessageActionBar
		}
	}
	value := fields[field]
	plain := false
	if name == "player_chat" && v.Protocol == 759 {
		if value == nil {
			value = fields["signedChatContent"]
		}
	} else if name == "player_chat" {
		filter, ok := fields["filterType"].(int32)
		if !ok || filter < 0 || filter > 2 {
			return Message{}, true, errInvalidMessage
		}
		if filter != 0 {
			msg.Filtered = true
			return msg, true, nil
		}
		// plainMessage 是原始字符串。即使恰好长得像 JSON 也不能当组件解释。
		if value == nil {
			value = fields["plainMessage"]
			plain = true
		}
	}
	if value == nil {
		return Message{}, true, errInvalidMessage
	}
	if !plain && !profile.For(v.Protocol).NBTChat {
		raw, ok := value.(string)
		if !ok || !utf8.ValidString(raw) {
			return Message{}, true, errInvalidMessage
		}
		// 翻译参数可能超出 float64 的精确整数范围。保持数字原文，仍只允许一个 JSON 值。
		dec := json.NewDecoder(strings.NewReader(raw))
		dec.UseNumber()
		if dec.Decode(&value) != nil || value == nil || strings.Trim(raw[dec.InputOffset():], " \r\n\t") != "" {
			return Message{}, true, errInvalidMessage
		}
		if includeComponent {
			msg.Component = json.RawMessage(raw)
		}
	}
	text := messageText{nbt: !plain && profile.For(v.Protocol).NBTChat}
	msg.Literal, err = text.appendNode(value, 0)
	if err != nil || !utf8.ValidString(text.String()) {
		return Message{}, true, errInvalidMessage
	}
	msg.Text = text.String()
	if includeComponent && msg.Component == nil {
		msg.Component, err = json.Marshal(value)
		if err != nil {
			return Message{}, true, errInvalidMessage
		}
	}
	return msg, true, nil
}

type messageText struct {
	strings.Builder
	nbt bool
}

// NbtOps 为了让同一列表的标签类型一致，会用只含空键的复合标签包装非复合元素。
// 只在读取 NBT 列表元素时拆这一层，不能把普通 JSON 的未知字段当作正文。
func (out *messageText) listItem(item any) any {
	if !out.nbt {
		return item
	}
	m, ok := item.(map[string]any)
	if !ok || len(m) != 1 {
		return item
	}
	if v, ok := m[""]; ok {
		return v
	}
	return item
}

// 本地没有服务器资源包。以键和有序参数表示翻译，忽略样式、悬停和点击元数据。
// 每个子节点单独判断，前面已有文本时不能吞掉后续翻译键。
func (out *messageText) appendNode(node any, depth int) (bool, error) {
	if depth > 64 {
		return false, errInvalidMessage
	}
	switch v := node.(type) {
	case string:
		out.WriteString(v)
		return true, nil
	case []any:
		literal := true
		for _, child := range v {
			ok, err := out.appendNode(out.listItem(child), depth+1)
			if err != nil {
				return false, err
			}
			literal = literal && ok
		}
		return literal, nil
	case map[string]any:
		text, literal := v["text"].(string)
		if literal {
			out.WriteString(text)
		} else if key, ok := v["translate"].(string); ok {
			out.WriteString(key)
			if args, ok := v["with"]; ok {
				if err := out.appendArgs(args, depth+1); err != nil {
					return false, err
				}
			}
		}
		// 未知组件只能贡献已识别的 extra，不能把数据字段拼入可匹配文本。
		if extra, ok := v["extra"]; ok {
			children, ok := extra.([]any)
			if !ok {
				return false, errInvalidMessage
			}
			ok, err := out.appendNode(children, depth+1)
			return literal && ok, err
		}
		return literal, nil
	case bool:
		out.WriteString(strconv.FormatBool(v))
	case json.Number:
		out.WriteString(v.String())
	case float32:
		out.WriteString(strconv.FormatFloat(float64(v), 'g', -1, 32))
	case float64:
		out.WriteString(strconv.FormatFloat(v, 'g', -1, 64))
	case int8:
		out.WriteString(strconv.FormatInt(int64(v), 10))
	case int16:
		out.WriteString(strconv.FormatInt(int64(v), 10))
	case int32:
		out.WriteString(strconv.FormatInt(int64(v), 10))
	case int64:
		out.WriteString(strconv.FormatInt(v, 10))
	}
	return false, nil
}

// 同类型整数列表在 NBT 中可能是专用数组。直接遍历，避免再分配一份参数切片。
func (out *messageText) appendArgs(value any, depth int) error {
	switch args := value.(type) {
	case []any:
		return writeMessageArgs(out, args, depth)
	case []int8:
		return writeMessageArgs(out, args, depth)
	case []int32:
		return writeMessageArgs(out, args, depth)
	case []int64:
		return writeMessageArgs(out, args, depth)
	default:
		return errInvalidMessage
	}
}

func writeMessageArgs[T any](out *messageText, args []T, depth int) error {
	if len(args) == 0 {
		return nil
	}
	out.WriteByte('(')
	for i, arg := range args {
		if i > 0 {
			out.WriteString(", ")
		}
		if _, err := out.appendNode(out.listItem(arg), depth); err != nil {
			return err
		}
	}
	out.WriteByte(')')
	return nil
}
