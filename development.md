# 构建、测试与覆盖率

本页保留开发入口。读者上手与安装见 [README.md](README.md) 和 [usage/install.md](usage/install.md)。

## 命令

```sh
make lint           # gofmt 检查 + go vet + 窗口模块语法检查
make unit           # 单测：生产包与 tests/unit 的浏览器侧用例
make coverage       # 覆盖率门禁：Go 语句与 Node 行，阈值 80%
make coverage-check # 门禁的拒绝路径：无效阈值、坏报告、低覆盖子集都必须失败
make integration    # 集成证据：需要页面壳或控制面 API 的用例（自动下载 envtest 二进制）
make package        # 写出扩展包与摘要到 dist/
```

`make integration` 使用 envtest 启动真实 kube-apiserver 与 etcd；`KUBEBUILDER_ASSETS` 指向 envtest 二进制目录，`make integration` 会下载并设置，且一次只跑一个包：每个用例各自启动控制面，端口不能重叠。容器探针用例还需要本机容器运行时。

## 单测

单测是覆盖率的唯一来源：`tests/unit/` 加载 `assets/app.js` 导出的窗口模块，用同目录 `harness.js` 的替身（假文档、假窗口、假 fetch、假时钟）驱动握手、目录读取、安装与升级呈现，由 `node --test` 运行；Go 侧覆盖目录投影、页面 readings、声明、打包与构建入口，不启动控制面、不访问网络。

## 覆盖率

`make coverage` 由 `hack/coverage.sh` 收集并判定：Go 取 coverprofile 的语句计数（原始计数，不用四舍五入的百分比），Node 取 lcov 的行计数，并要求报告里的源文件集合与 `git ls-files ':(glob)assets/**/*.js'` 完全一致——多一个或少一个都失败，因为 Node 22 没有 `--test-coverage-include-all`。测试代码、集成用例与第三方模块不进分母。

`COVERAGE_MIN`、`GO_RUN`、`NODE_NAME_PATTERN` 只用来验证门禁的通过与失败路径；CI 不传这些变量。

## 源码布局

| 路径 | 内容 |
|---|---|
| `catalogue/`、`catalogue/definitions/` | 目录来源与随包定义 |
| `appcenter/` | 页面、窗口清单与 readings |
| `declaration/`、`artifact/` | 声明与打包 |
| `assets/` | 随包的浏览器资产 |
| `cmd/kos-appstore/` | 打包命令入口 |
| `tests/unit/`、`tests/integration/` | 单测与需要真实 API 的契约证据 |
