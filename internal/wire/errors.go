package wire

import "errors"

var (
	ErrInvalidFrameLength         = errors.New("帧长度必须是正数且最多占三个字节")
	ErrInvalidUTF8                = errors.New("字符串不是有效的 UTF-8")
	ErrFieldRange                 = errors.New("字段值超出协议范围")
	ErrInvalidCount               = errors.New("数组元素数量与包体不符")
	ErrPacketType                 = errors.New("生成包的实际类型与协议或包名不符")
	ErrNegativeLength             = errors.New("长度前缀为负数")
	ErrStringTooLong              = errors.New("字符串超过协议最大长度")
	ErrDecompressedLengthMismatch = errors.New("解压后长度与声明不符")
)
