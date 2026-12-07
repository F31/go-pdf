# ADR-0015: Brotli 流过滤器依赖

日期：2026-12-07｜状态：已采纳

## 背景

Poppler 26.10 启用了 Brotli 流（`/Filter /BrotliDecode`），PDF Association 也在
推动 Brotli 作为 zlib 之外的压缩选项。当前 Core 的过滤器链只支持 Flate、LZW、
ASCII85、ASCIIHex、RunLength 和 Predictor；遇到 `BrotliDecode` 返回
`FLT-UNKNOWN-FILTER`，含 Brotli 对象流/内容流的文档无法打开或渲染。

Brotli（RFC 7932）包含上下文建模、静态字典和复杂状态机，自研解码器的工作量和
fuzz 面都远大于收益。Go 标准库与 `golang.org/x/*` 均不提供 Brotli 解码。

## 决策

- Core 引入 `github.com/andybalholm/brotli`（MIT，纯 Go，无 CGO）用于**只解压**
  `BrotliDecode` 流，入口为 `brotli.NewReader`。
- 仅允许在 `internal/filter` 使用；不得出现在公共 API、`displaylist` 或 provider
  契约中。
- 解码结果仍经由现有 `limitedReader`，受 `MaxStreamBytes`、`MaxTotalDecoded`、
  `MaxInflateRatio`（适用时）和 context 取消约束；不额外添加 predictor。
- `BrotliDecode` 视为 Core supported；缺失解码能力不再返回 `Unsupported`。
- 依赖版本固定在 `go.mod`，并在 `THIRD_PARTY.md` 登记许可与用途，更新
  `scripts/check-deps.sh` 白名单。

## 备选方案

| 方案 | 结论 |
| --- | --- |
| 自研纯 Go Brotli 解码器 | 状态机、静态字典与安全面过大，否决 |
| 外部 `brotli`/`libbrotlidec` 进程 provider | 流过滤器位于 Core 解析链，进程适配复杂且增加部署依赖，否决作为默认；保留为未来隔离选项 |
| 不引入依赖，保持 Unsupported | 短期 PDF 罕见，但遇到即硬失败且拉大与 Poppler 的差距，不采纳 |

## 影响

- 模块依赖从“仅 `golang.org/x/*`”放宽为“`golang.org/x/*` + 经 ADR 批准的纯 Go
  依赖”；依赖策略仍由 `check-deps.sh` 显式白名单强制。
- 静态二进制体积增加（Brotli 含静态字典，量级为百 KB；以实际构建测量为准）。
- 新增 `BrotliDecode` 支持需同步 `capabilities.go`、README 与过滤器 fuzz/测试。
- 不改变现有过滤器、错误码或预算语义；截断/非法 Brotli 数据返回可分类错误。
