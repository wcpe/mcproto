package nbt

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"math"
	"time"

	"github.com/wcpe/mcproto/internal/wire"
)

// 旧版物品允许短长度的 gzip 流，解压后仍受独立的 NBT 预算限制。
const maxCompressedNBTPlain = 2 << 20

// ReadCompressed 读取旧版 Slot 使用的 short 长度前缀 gzip NBT。
// -1 表示没有 NBT，其他长度必须完整消费一个 gzip 流。
func ReadCompressed(r *wire.Reader) any {
	length := r.Int16()
	if r.Err() != nil || length == -1 {
		return nil
	}
	if length < 0 {
		r.Fail(fmt.Errorf("compressed NBT 长度非法: %d", length))
		return nil
	}
	compressed := r.Bytes(int(length))
	if r.Err() != nil {
		return nil
	}
	source := bytes.NewReader(compressed)
	reader, err := gzip.NewReader(source)
	if err != nil {
		r.Fail(fmt.Errorf("compressed NBT gzip 头无效: %w", err))
		return nil
	}
	reader.Multistream(false)
	decoded, readErr := io.ReadAll(io.LimitReader(reader, maxCompressedNBTPlain+1))
	closeErr := reader.Close()
	if readErr != nil {
		r.Fail(fmt.Errorf("compressed NBT 解压失败: %w", readErr))
		return nil
	}
	if closeErr != nil {
		r.Fail(fmt.Errorf("compressed NBT gzip 结束失败: %w", closeErr))
		return nil
	}
	if len(decoded) > maxCompressedNBTPlain || source.Len() != 0 {
		r.Fail(fmt.Errorf("compressed NBT 超过解压预算或存在尾随输入"))
		return nil
	}
	if len(decoded) == 0 || decoded[0] != TagCompound {
		r.Fail(ErrInvalidTag)
		return nil
	}
	nr := wire.NewReader(decoded)
	value := ReadTagged(nr, true)
	if nr.Err() != nil {
		r.Fail(fmt.Errorf("compressed NBT 内容无效: %w", nr.Err()))
		return nil
	}
	if nr.Remaining() != 0 {
		r.Fail(fmt.Errorf("compressed NBT 多余 %d 字节", nr.Remaining()))
		return nil
	}
	return value
}

// WriteCompressed 写入旧版 Slot 使用的 short 长度前缀 gzip NBT。
func WriteCompressed(w *wire.Writer, value any) error {
	// 接口内的 nil map 和无类型 nil 都表示缺失标签。非 nil 空 map 仍是复合根。
	tag, ok := value.(map[string]any)
	if value != nil && !ok {
		return ErrInvalidTag
	}
	if tag == nil {
		w.Int16(-1)
		return nil
	}
	plain := wire.NewWriterCap(128)
	if err := WriteTagged(plain, value, true); err != nil {
		return err
	}
	if plain.Len() > maxCompressedNBTPlain {
		return fmt.Errorf("compressed NBT 超过解压预算")
	}
	var compressed bytes.Buffer
	writer := gzip.NewWriter(&compressed)
	writer.Header.ModTime = time.Time{}
	writer.Header.OS = 0
	if _, err := writer.Write(plain.Bytes()); err != nil {
		return fmt.Errorf("compressed NBT gzip 写入失败: %w", err)
	}
	if err := writer.Close(); err != nil {
		return fmt.Errorf("compressed NBT gzip 关闭失败: %w", err)
	}
	if compressed.Len() > math.MaxInt16 {
		return fmt.Errorf("compressed NBT 超过 short 长度: %d", compressed.Len())
	}
	w.Int16(int16(compressed.Len()))
	_, _ = w.Write(compressed.Bytes())
	return nil
}
