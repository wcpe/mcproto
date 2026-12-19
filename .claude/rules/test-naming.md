# 测试命名规则

测试函数与方法名必须纯英文，禁止中文命名。

## 规则

- 单元测试：`TestXxx`（Xxx 大驼峰英文），子测试名可用中文描述场景
- 表驱动测试的场景名（name 字段）可以用中文，因为它不是方法名
- 基准测试：`BenchmarkXxx` 同样纯英文
- 示例：`TestVarIntRoundtrip`、`TestSendAfterCloseReturnsErrorNotPanic`、`TestIllegalTransitions`

## 反面示例（禁止）

- `func Test合法迁移链(t *testing.T)` —— 中文函数名违反 Go 社区惯例，
  在部分工具链（lint、覆盖率报告、IDE 索引）上显示与检索都受影响

## 理由

Go 生态的测试工具链以英文标识符为事实标准；混合语言命名让 grep/索引/
报告都不一致。测试名是代码不是文案——文案性描述放子测试名或注释里。
