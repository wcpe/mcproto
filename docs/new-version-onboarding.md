# 新版本协议接入流程

mcproto 的协议定义即数据：接入新版本的主工序是录制数据文件，库代码原则上不动。本文是标准作业流程。

## 工序

1. 取数据：从 minecraft-data（PrismarineJS，MIT）取目标版本 protocol.json，放入 data/protos/<协议号>.json
2. 注册版本：data/data.go 的 GameVersion 表加协议号到游戏版本名映射
3. 装载验证：go test ./data 全版本装载回归自动覆盖新文件；装载失败说明数据引入了新的类型构造，先进 schema/types.go 补解析
4. 差分工作单：go run ./cmd/protodiff -from <邻近旧版> -to <新版> 出包表差异，重点看 added/removed——新增包是否要动作层 API，移除包是否打破现有假设
5. 覆盖审计：go test ./schema -run TestAuditNativeCoverage——若出现新 native 盲区，评估实现或登记白名单
6. 一致性回归：go test ./schema 字节级往返自动覆盖；破的真缺陷优先修数据解释层而非数据本身
7. 真机验证：起对应版本离线服务器进游+移动+动作冒烟。版本跨度大时注意流程级差异（见下）

## 流程级差异经验（血泪实录）

- 764（1.20.2）：登录开始包 hello 布局变为 name+固定 16 字节 UUID；登录成功后必须回 login acknowledged（serverbound 0x03）否则双方互等死锁
- 765（1.20.2）：login 与 play 之间插入 configuration 阶段，必须应答 finish_configuration 才能进 play
- 766+（1.20.5）：configuration 阶段增加 select_known_packs 协商，客户端不应答服务器永远等待
- 移动包族版本漂移：steer_vehicle（763 形态）在 1.21.x 被 player_input（bitflags 位掩码）替代
-  exotic 原生类型：版本数据可能引用 protodef 原生实现的打包类型（如 773/774 的 lpVec3），宽容解码可保感知层跨越，完整实现需对照 protodef 源码

## 禁忌

- 禁止在库代码里硬编码包 id——一切走 schema 包表查名
- 禁止为迁就数据缺陷改测试预期——数据问题修数据，解释问题修解释器
