package wire

import "errors"

var (
	ErrNegativeLength             = errors.New("长度前缀为负数")
	ErrStringTooLong              = errors.New("字符串超过协议最大长度")
	ErrDecompressedLengthMismatch = errors.New("解压后长度与声明不符")
)
