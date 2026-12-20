// Package genproto 及子包：protogen 静态编译产物（逐协议号一子包）。
//
// 生产语义：直译包（flat-native 字段布局）携带字节级对拍门禁验证的
// 静态编解码——编码 4.3x、解码 21.6x 且零分配（相对解释器基准）。
// 非直译包只出结构体不出 codec，生产路径仍走解释器。
//
// schema 差分变更后必须 sh genproto/regen.sh 再生成并跑对拍测试。
package genproto
