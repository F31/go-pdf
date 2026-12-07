# G8 Preview render baseline

日期：2026-12-07
用途：记录 Preview 渲染基准与首轮优化结果；只用于同机比较，不是跨机承诺。

## 环境

- Go 1.25.0 linux/amd64，`CGO_ENABLED=0` 构建
- CPU：Intel Core Ultra 9 275HX（24 vCPU）
- 样本：`render/bench_test.go` 合成单页，612×792 pt，72 DPI，白底
- 字体：base-14 Helvetica，`render.BuiltinFonts()`
- 命令：

```bash
go test ./render/ -run=^$ -bench 'BenchmarkRender(Vector|Text|Image|Transparency)$' -benchmem -count=1
```

基准页面：

| 场景 | 内容 |
| --- | --- |
| Vector | 600 个填充矩形 + 600 条描边线 |
| Text | 45 行 Helvetica 文本，约 2,300 个字形 |
| Image | 256×256 RGB 图像放大到 512×720 |
| Transparency | 200 个矩形的透明 Form group |

## 结果（单次采样）

| 场景 | 优化前 ns/op | 优化前 B/op | 优化前 allocs | 优化后 ns/op | 优化后 B/op | 优化后 allocs |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Vector | 9,628,646 | 7,797,338 | 32,941 | 9,087,983 | 7,797,333 | 32,941 |
| Text | 11,336,596 | 15,315,524 | 19,476 | **2,540,396** | **3,061,265** | **4,212** |
| Image | 22,382,282 | 4,788,018 | 368,715 | 13,316,138 | 3,313,753 | 77 |
| Transparency | 9,741,716 | 6,405,147 | 4,997 | 8,740,951 | 6,406,483 | 4,997 |
| Vector tiles (256 px) | — | — | — | 9,219,199–9,729,697 | 7,845,895 | 34,565 |

优化后约：Image **−40% 耗时、allocations 从 368k 降到 77**；Text **−78% 耗时、allocations 从 19.5k 降到 4.2k**；其余场景差异在单次采样噪声范围内。

## 已落地优化

- 图像解码前先做设备 bbox 剔除；区域/tile 外图像不再解码。
- 同一次渲染内按 `ImageRef` 缓存解码结果，重复绘制只解码一次；掩码图像共享同一缓存。
- 常见像素类型（RGBA/NRGBA/Gray/Alpha/YCbCr/CMYK）直接读取 `Pix`，不再逐像素走 `image.Image.At` 接口。
- 软蒙版 alpha 采样对 `*image.Alpha`/`*image.Gray` 直接读取。
- 仅填充文本 run 增加按页渲染内的 tile 缓存：键为字体、字形相对矩阵与填充色，16 MiB 上限；重复行不再逐字形重光栅化。

## 显示列表缓存后的热渲染基线

`Page.DisplayList` 默认缓存后，基准中的 `RenderRegion` 反复渲染同一页会复用显示列表；下列是
`-count=5` 中位数（2026-12-07，显示列表缓存开启）：

| 场景 | ns/op | B/op |
| --- | ---: | ---: |
| Vector | 6,276,460 | 6,008,200 |
| Vector tiles (256 px) | 6,355,412 | 6,057,302 |
| Text | 1,863,375 | 2,222,728 |
| Text shared cache | 1,355,075 | 1,942,918 |
| Image | 14,073,247 | 3,114,512 |
| Image shared cache | 12,534,248 | 1,942,307 |
| Transparency | 7,520,620 | 6,045,068 |

门禁：

```bash
RENDER_PERF_GATE=1 ./scripts/render-perf-gate.sh
```

基线在 `scripts/render-baseline.txt`，默认 10% 容差；该基线只对同机有效，换机必须重测。
渲染门禁必须在空闲 runner 上运行：瞬时负载会让所有基准整体漂移 20–30%，造成假失败；失败时先复测并重设基线。
`PERF_GATE=1` 的 Core 门禁与渲染门禁相互独立。

## 公共缓存

新增 `render.Cache`（`NewCache`/`Clear`/`Stats`），通过 `PageOptions.Cache` 跨渲染复用解码图像与仅填充文本 run tile：

| 场景 | 结果 |
| --- | ---: |
| Image 冷渲染（无 Cache） | 13.71 ms / 3.31 MB / 77 allocs |
| Image 热渲染（共享 Cache） | 13.41 ms / 3.31 MB / 76 allocs |
| Text 冷渲染（仅页内缓存） | 2.99 ms / 3.06 MB / 4,211 allocs |
| Text 热渲染（共享 Cache） | 2.97 ms / 2.78 MB / 3,864 allocs |

该样本解码成本占比不高，耗时差异有限；对高成本解码（大 JPEG/JPX）收益更明显。文本共享缓存只省去每轮首个 run 的光栅化，页内 45 行仍由 per-render tile 缓存命中。缓存有字节上限与 LRU 驱逐；`RenderPagesEach` 与 `RenderTiles` 在未显式提供时自动创建任务级缓存。

## 分块与索引实验

`BenchmarkRenderTilesVector`（612×792，256 px tile）约 9.2–9.7 ms、34,565 allocs。曾尝试在 `RenderTiles` 预建顶层 bbox 索引；由于 path/text/image 已各自做 bbox 剔除，额外索引对 path-heavy 页没有收益并略增开销，已回退。仅保留 `Group`/`Shading` 的 bounds 剔除。

## 组与软蒙版有界缓冲

隔离组与非隔离组（Alpha≥1）现在按 `Group.Bounds ∩ output` 分配离屏缓冲；knockout 组与父级 soft mask/mask 场景保守回退整页。200×200 组在 2000×2000 页上，离屏缓冲由约 16 MB 降到约 160 KB（`TestGroupSurfaceUsesBounds` 校验最大瞬态分配 <1 MB）。

knockout 组也已按 `Group.Bounds` 分配 `off`/`base`，每个元素的 `item`/`blended` 缓冲按元素 bounds 交集分配；`TestKnockoutSmallBounds` 覆盖小 BBox knockout。

软蒙版也按 `SoftMask.BBox ∩ output` 渲染 surface，再写入全页 alpha；200×200 蒙版在 2000×2000 页上，RGBA surface 由约 16 MB 降到约 160 KB，全页 alpha（约 4 MB）保留以维持消费者坐标。`TestSoftMaskSurfaceUsesBounds` 校验最大瞬态分配 <8 MB。

验证：`POPPLER_CORPUS=1 go test ./render -run TestPopplerCorpusQuality` 的 57 页样本仍为 PSNR p50 25.74、SSIM p50 0.935、fallback 16/57，与改动前一致；0 render_error。

`clip × pattern mask × soft mask` 的组合按 `(clipID, maskPtr, softMaskPtr)` 在单次渲染内缓存为合成 alpha，composite/image/shading/mesh 只做一次 alpha 乘法；缓存上限 8 张全页 mask。`TestRenderClipSoftMask` 覆盖裁剪与软蒙版叠加。

组 bounds 无效时回退整页，并通过 `PageOptions.Diagnose` 回调报 `RND-GROUP-FULLPAGE`（`TestGroupFullPageDiagnostic`）；该回调可并发调用，调用方自行去重。

## 图像缩小插值与语料质量

图像采样新增缩小 box filter（大 footprint 使用最多 4×4 有界采样）与 `/Interpolate=true` 放大 bilinear；未声明插值的放大仍为最近邻。57 页 Poppler 样本：

| 指标 | 插值前 | 插值后 |
| --- | ---: | ---: |
| PSNR p50 | 25.74 | **26.50** |
| SSIM p50 | 0.935 | **0.942** |
| fallback | 16/57 | **14/57** |

0 render_error。单元测试：`TestSampleFilteredNearest/Bilinear/Downscale`。

## 逐字形 mask

仅填充文本（mode 0）按 `(font, code/CID, 线性矩阵, 1/4px 亚像素, provider)` 缓存字形 coverage，≤128px、单渲染 8 MiB 上限；绘制时按填充色 tint。`DisableGlyphCache` 可关闭。

- `BenchmarkRenderTextVaried`（45 行不同文本）：run 级缓存约 22 ms；逐字形缓存约 7–8 ms（同机、负载相近，仅作相对参考）。
- `BenchmarkRenderText`（45 行相同文本）：run 级缓存约 4.3 ms；逐字形缓存约 6.7 ms（首行逐字形光栅化更贵，后续行仍由 run 缓存命中）。
- 57 页 Poppler 样本：PSNR p50 26.49、SSIM p50 0.942、fallback 14/57、0 render_error；与仅插值时基本一致。
- Poppler 57 页样本：PSNR p50 26.49、SSIM p50 0.942、fallback 14/57，与逐字形缓存前基本一致。

`scripts/render-baseline.txt` 中 `BenchmarkRenderText` 仍是旧 run 缓存基线；启用逐字形缓存后需在空闲主机重新校准渲染门禁。

### 采样微基准

`BenchmarkSampleFiltered`（1024×1024）：nearest ~15 ns、bilinear ~49 ns、box4×4 ~250 ns，均 0 allocs。

### tile 等价

`TestTilesMatchFullPage` 与 `TestTilesMatchFullPageSoftMask` 校验整页渲染与 16px tile 拼接逐像素一致（组 + clip、软蒙版）。顶层 bbox 索引实验对 path-heavy 页无收益，已回退；组/Shading 仍按 bounds 逐项剔除。

## 后续

- 显示列表缓存、字形 mask 缓存、组/软蒙版按 bounds 分配、tile 空间索引仍未落地。
- 文本 run 缓存仍是 per-render、仅填充；`render.Cache` 目前只存解码图像，字形 mask 待接入。
- 这些数字不是发布门禁；门禁需在固定语料与稳定 runner 上以 P50/P95 校准。
