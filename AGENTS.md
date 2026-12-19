# mcproto — AI 代理入口

## 项目定位
Minecraft 多版本协议库（Go，763-774 全协议号），数据驱动 schema + 静态 codec 生成，性能优先。消费者：mcbot 压测机器人、JianManager、mc-testkit。

## 必读
- `.claude/rules/` 全部规则（提交/注释/测试/范围/隐私/格式/禁绕路/文档演进）
- `docs/CONVENTIONS.md` 分包规则与依赖方向

## 最高频硬约束
- 热路径零反射零线性查找，编译期直连
- 离线模式为主，在线模式留接口 + TODO
- 测试真实断言：字节级对照/真机连接
- 提交中文、PR squash、规则见 .claude/rules/git-commit.md
