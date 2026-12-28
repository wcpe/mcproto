# mcproto 文档

## 使用者入口

- [根目录 README](../README.md) 了解定位、安装和最小连接示例
- [公开 API 面](../API.md) 了解可依赖的包和内部边界
- [安全政策](../SECURITY.md) 报告安全问题
- [支持说明](../SUPPORT.md) 准备问题和选择 issue 模板

## 维护者入口

- [新版本协议接入流程](new-version-onboarding.md) 录入 schema、注册版本和完成验收
- [发布说明](release.md) 版本推导、CHANGELOG 和 Go module 发布
- [编码与协作规范](CONVENTIONS.md) 包边界、性能和测试要求
- [贡献指南](../CONTRIBUTING.md) 本地检查、PR 和安全边界

协议数据的真源是 `data/` 和 schema 定义。过程日志、抓包、性能读数和真实服务端结果放在 `.tmp/` 或库外，不放入长期文档。
