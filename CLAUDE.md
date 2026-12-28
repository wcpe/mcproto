# Claude 协作入口

本文件与 [AGENTS.md](AGENTS.md) 共同作为仓库协作入口。开始工作前先阅读 `AGENTS.md` 和 `.claude/rules/` 下与当前任务相关的规则。

## 工作顺序

1. 确认当前分支、工作区和 PR 范围
2. 先读 `docs/CONVENTIONS.md`、测试规则和隐私规则
3. 修改协议数据时执行[新版本接入流程](docs/new-version-onboarding.md)
4. 代码、测试和长期文档在同一个 PR 中保持同步
5. 提交前运行格式、测试、静态检查和隐私扫描

## 重要边界

- `mcproto` 负责协议、会话、codec、版本数据和协议 testkit
- bot 编排、场景调度和服务端业务判定属于上层应用
- 服务端 PASS/FAIL 必须来自真实服务端或 harness 结果，客户端自报状态不能替代它
- 凭据、真实地址、绝对路径和过程性验收材料不得入库
