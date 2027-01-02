package session

import (
	"errors"

	"github.com/wcpe/mcproto/internal/wire"
	"github.com/wcpe/mcproto/profile"
	"github.com/wcpe/mcproto/schema"
)

// ErrUnknownEntityMetadataType 表示服务端使用了当前协议表没有定义的元数据序列化类型。
var ErrUnknownEntityMetadataType = errors.New("实体元数据序列化类型未知")

// EntityMetadataEntry 保留协议索引、序列化类型名和按该类型解出的值。
// Index 的业务含义依赖实体类型。Value 的具体 Go 类型遵循当前版本的 schema。
type EntityMetadataEntry struct {
	Index uint8
	Type  string
	Value any
}

// 元数据值没有长度前缀。必须在读值之前确认序列化类型，不能沿用通用 switch
// 未匹配时按 void 处理的行为，否则值中的字节可能被当作下一个索引或结束标志。
func (e *EntityEvent) readMetadata(v *VersionedConn, r *wire.Reader) error {
	reg := v.Reg
	types, values, err := metadataLayout(reg)
	if err != nil {
		return err
	}
	for {
		index := r.Byte()
		if r.Err() != nil {
			return errInvalidEntity
		}
		if index == 0xff {
			return nil
		}
		raw, err := schema.Read(reg, types, r, nil)
		if err != nil {
			return errInvalidEntity
		}
		name, ok := raw.(string)
		ty, found := values.Fields[name]
		if !ok || !found {
			return ErrUnknownEntityMetadataType
		}
		value, err := schema.Read(reg, ty, r, nil)
		if err != nil || r.Err() != nil {
			return errInvalidEntity
		}
		// 可选项可以缺省，但必填项不能用 NBT 结束标签代替正文。
		if name == "component" && value == nil {
			return errInvalidEntity
		}
		if !profile.For(v.Protocol).NBTChat && value != nil && (name == "component" || name == "optional_component") {
			raw, ok := value.(string)
			if !ok || !validEntityJSONComponent(raw) {
				return errInvalidEntity
			}
		}
		e.Metadata = append(e.Metadata, EntityMetadataEntry{Index: index, Type: name, Value: value})
	}
}

// 763..765 内联条目并引用参数化的值类型，766 起条目具名且值分支直接内联。
// 使用注册表中已建立的类型映射和分支表，不复制各版本的序列化编号。
func metadataLayout(reg *schema.Registry) (*schema.Mapper, *schema.Switch, error) {
	ty, _ := reg.Lookup("entityMetadata")
	loop, ok := ty.(*schema.EntityMetadataLoop)
	if !ok || loop.EndVal != 255 {
		return nil, nil, errInvalidEntity
	}
	entry := loop.Type
	if name, ok := entry.(schema.Native); ok {
		entry, _ = reg.Lookup(string(name))
	}
	c, ok := entry.(*schema.Container)
	if !ok || len(c.Fields) != 3 || c.Fields[0].Name != "key" || c.Fields[1].Name != "type" || c.Fields[2].Name != "value" {
		return nil, nil, errInvalidEntity
	}
	types, ok := c.Fields[1].Type.(*schema.Mapper)
	if !ok || types.Type != schema.Native("varint") {
		return nil, nil, errInvalidEntity
	}
	value := c.Fields[2].Type
	if ref, ok := value.(*schema.TypeApply); ok {
		value, _ = reg.Lookup(ref.Name)
	}
	values, ok := value.(*schema.Switch)
	if !ok {
		return nil, nil, errInvalidEntity
	}
	return types, values, nil
}
