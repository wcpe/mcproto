package genproto

import (
	"github.com/wcpe/mcproto/internal/nbt"
	"github.com/wcpe/mcproto/internal/wire"
)

// LegacySlot 对应 1.7 的短整数物品编号、损伤值和压缩复合标签。编号 -1 是空槽。
type LegacySlot struct {
	BlockID int16
	Count   int8
	Damage  int16
	NBT     map[string]any
}

// LegacyPosition 表示 1.7 分开编码的三轴，告示牌和方块实体使用有符号短整数 Y。
type LegacyPosition struct {
	X int32
	Y int16
	Z int32
}

// ReadLegacyNBT 读取旧版网络复合标签，空标签不会变成空对象。
func ReadLegacyNBT(r *wire.Reader) map[string]any {
	value, _ := nbt.ReadCompressed(r).(map[string]any)
	return value
}

// WriteLegacyNBT 把不能编码的标签报告给帧的构造方。
func WriteLegacyNBT(w *wire.Writer, tag map[string]any) {
	if tag == nil {
		w.Int16(-1)
		return
	}
	if err := nbt.WriteCompressed(w, tag); err != nil {
		w.Fail(err)
	}
}

// ReadLegacySlot 读到空槽时立即返回，不消耗下个槽位的数据。
func ReadLegacySlot(r *wire.Reader) LegacySlot {
	slot := LegacySlot{BlockID: r.Int16()}
	if slot.BlockID != -1 && r.Err() == nil {
		slot.Count = int8(r.Byte())
		slot.Damage = r.Int16()
		slot.NBT = ReadLegacyNBT(r)
	}
	return slot
}

// WriteLegacySlot 只在物品存在时携带数量、损伤值和标签。
func WriteLegacySlot(w *wire.Writer, slot LegacySlot) {
	w.Int16(slot.BlockID)
	if slot.BlockID != -1 {
		w.Byte(byte(slot.Count))
		w.Int16(slot.Damage)
		WriteLegacyNBT(w, slot.NBT)
	}
}
