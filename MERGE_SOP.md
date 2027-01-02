# 合并代码标准规范（SOP）与合并记录

本文档记录将上游 `upstream/main` 合并到生产分支 `main_sunnchao` 的标准流程，并按时间倒序或正序追加每次合并的轨迹。

## 1. 分支与版本约定

- 上游仓库：`upstream`（`https://github.com/QuantumNous/new-api.git`），分支 `upstream/main`
- 生产仓库：`origin`（`https://github.com/sunnchao/new-api.git`），分支 `main_sunnchao`
- 版本号文件：仓库根目录 `VERSION`，格式 `vMAJOR.MINOR.PATCH`（例如 `v1.1.216`）
- 每次合并后常规发布递增 PATCH 版本：
  - 修改 `VERSION` 为下一个版本号
  - 提交信息：`chore(release): bump version to vX.Y.Z`（仅包含 `VERSION` 变更，与历史发布提交保持一致）
  - Tag 名与 `VERSION` 完全一致，使用轻量 tag 打在版本提交上（历史 tag 为 commit 对象）
- 推送 tag 后会自动触发以下 GitHub Actions：
  - `Release (Linux, macOS, Windows)`（`.github/workflows/release.yml`）
  - `Publish Docker image (Multi Registries, native amd64+arm64)`（`.github/workflows/docker-build.yml`）
  - 注：`Build Electron App`（`.github/workflows/electron-build.yml`）与 `electron/` 目录已于 `v1.1.235` 跟随上游 `#8916` 下线。
- `CI` workflow 仅由 `pull_request` 触发，直接推送分支不会触发 `CI`。

## 2. 合并标准步骤

1. **准备与基线确认**
   - 确认当前分支为 `main_sunnchao`，工作区状态清晰（或先将本次合并相关未提交变更纳入跟踪）。
   - 拉取上游：`git fetch upstream`。
   - 记录合并前基线：
     ```bash
     git rev-parse HEAD
     git rev-parse upstream/main
     git merge-base HEAD upstream/main
     git log --oneline $(git merge-base HEAD upstream/main)..upstream/main
     git diff --stat $(git merge-base HEAD upstream/main) upstream/main
     ```
2. **冲突预检**
   - 使用 `--no-commit --no-ff` 合并，保留合并状态以便逐项处理：
     ```bash
     git merge upstream/main --no-commit --no-ff
     git diff --name-only --diff-filter=U
     ```
   - 如需只查看冲突文件而不改动工作区，可先使用 `git merge-tree` 或先合并后在冲突状态中审查。
3. **解决冲突**
   - 逐文件对比 `HEAD`（本地）、`upstream/main`（上游）与共同祖先（merge-base），禁止机械执行 `--ours` / `--theirs`。
   - 上游的功能、安全修复、依赖升级、Bug 修复优先保留；本地生产分支特性（充值活动、IP 签到、负余额折半、登录字段、订阅计费、Token 修复、头像等）在语义兼容的前提下保留。
   - 当上游不存在某个本地特性时，先确认上游代码中确实没有对应逻辑，再完整删除本地特性及其依赖、路由、配置、前端界面、i18n、测试与迁移入口，避免半删除状态。
   - 涉及计费、数据库迁移、认证、前端 UI 时遵守 `AGENTS.md` 中的强制规则（billing 规则门禁、三数据库兼容、i18n、前端组件复用等）。
   - 解决冲突后删除残留冲突标记，并对修改后的 Go 文件执行 `gofmt`。
4. **验证**
   - 后端：
     ```bash
     gofmt -w $(git diff --name-only --diff-filter=ACMR -- '*.go')
     go build ./...
     go test ./... -run '^$' -count=1
     ```
     并对受影响的包运行定向测试（model、controller、service、router、middleware 等）。
   - 前端（如涉及）：
     ```bash
     cd web
     bunx oxfmt -c .oxfmtrc.json --write <changed-files>
     bunx oxlint <changed-files>
     bunx vitest run <affected-test-dirs>
     ```
     记录全量 `bun check -b` 中已有的历史错误基线，避免把已有问题误判为本次引入。
   - 清理检查：搜索被删除特性的残留引用，运行 `git diff --check`，确认无未跟踪临时文件。
   - 注意：不要盲目依赖单测；若全量测试存在历史失败，应在合并记录中注明基线对比结果。
5. **提交合并**
   ```bash
   git add -A
   git diff --cached --check
   git commit -m "Merge upstream/main into main_sunnchao"
   ```
   提交信息中可补充本次冲突解决与删除/保留的本地特性摘要。
6. **记录合并**
   - 在本文件“合并记录”中追加一条记录，至少包含：
     - 合并日期、合并提交、合并前本地 `HEAD`、上游 `HEAD`、merge-base
     - 上游提交清单（`git log --reverse --format='- `%h` %s' <merge-base>..upstream/main`）
     - 冲突文件与每个冲突的解决方案
     - 本次本地修改/删除/保留的特性说明及关键文件
     - 验证命令与结果
     - 版本号、tag、推送情况与 workflow 结果
7. **版本发布与推送**
   ```bash
   # 1) 更新 VERSION 为下一个版本号（仅修改 VERSION）
   git add VERSION
   git commit -m "chore(release): bump version to vX.Y.Z"
   # 2) 在版本提交上创建轻量 tag
   git tag vX.Y.Z
   # 3) 推送分支与 tag
   git push origin main_sunnchao
   git push origin vX.Y.Z
   ```
8. **监测编译结果**
   ```bash
   gh run list --limit 20
   gh run watch <run-id>
   ```
   重点确认 tag 触发的 Release / Docker workflow 结果，并记录失败原因与处理。

## 3. 合并记录

### 2026-12-17 — 合并 upstream/main 到 main_sunnchao（版本 v1.1.217）

#### 基本轨迹

- 合并提交：`e704f4c22` — `Merge upstream/main into main_sunnchao`
- 合并前本地 HEAD：`97466c8c7`（`chore(release): bump version to v1.1.216`）
- 上游 HEAD：`1ed507031`（`fix(plugins): 修复豆包视频单张参考图丢失和百炼图片模型映射失败 (#8622)`）
- merge-base：`6e40d9a63`
- 上一次上游同步：`ac2169d2d`（将 `6e40d9a63` 合入本地 `d335baf98`）
- 合并前本地独有提交：
  - `2dded1597` `fix(billingexpr): allow request rules on fixed pricing`
  - `97466c8c7` `chore(release): bump version to v1.1.216`
- 上游新增提交：31 个，涉及 219 个文件，`+6593 / -1730`
- 合并提交相对本地第一父提交：285 个文件，`+6753 / -3928`

#### 上游提交清单（`6e40d9a63..1ed507031`）

- `7572c7598` docs(security): document admin subscription permissions and AI triage guardrails (#8595)
- `bdad04609` fix(relay): rewrite native Gemini stream URL in advanced custom channels (#8602)
- `bc4b67acf` feat(plugins): 支持只读 GET 路由，查询可用模型和上游资源 (#8616)
- `20649adf1` feat(openai): treat gpt-6.3-astra like other GPT-6 models for token limit and sampling params (#8613)
- `fc1800b39` Merge commit from fork
- `e9f1bef02` Merge commit from fork
- `3e2163258` chore(deps): bump github.com/klauspost/compress from 1.18.7 to 1.20.2 (#8618)
- `74e8edc8d` chore(deps-dev): bump cross-spawn from 7.0.6 to 7.1.2 in /electron (#8562)
- `fc58d962e` chore(deps-dev): bump @rsbuild/plugin-react from 2.1.0 to 2.1.1 in /web (#8222)
- `9ae913537` chore(deps-dev): bump oxlint from 1.74.0 to 1.93.0 in /web (#8224)
- `782f63f6a` chore(deps-dev): bump @types/node from 26.2.0 to 26.6.6 in /web (#8221)
- `4a07196d7` chore(deps): bump @hookform/resolvers from 5.9.1 to 7.0.5 in /web (#8220)
- `657fcd763` chore(deps): bump @hugeicons/core-free-icons from 4.3.0 to 4.4.0 in /web (#8223)
- `1a28c9d07` feat(alibaba): add happywan video model to task plugin (#8578)
- `8cbf6f6f6` feat(vidu): prefer watermarked video url in task result and artifacts (#8447)
- `f165fba68` fix: support OpenAI custom tools in Chat Completions and Responses conversion (#8520)
- `464c58998` fix(notify): track settled wallet balance for low-quota reminders (#8537)
- `abb94811a` fix(plugins): declare Doubao draft task dependencies on the OpenAI video protocol (#7547)
- `8a84f11a2` fix(deps): bump brotli to v1.2.7 for CVE-2026-111497 (#8262)
- `4efdd213f` fix(deps): patch Go, Web and Electron dependencies and stabilize SQLite settlement tests (#8621)
- `233c4de4a` fix(i18n): distinguish Timing from Time in ru and vi usage log headers (#8571)
- `a99e6f9df` fix(i18n): 修正简繁中文和日文的 image 词条 (#8498)
- `eb34206a1` fix(web): preserve price sync pagination and clarify console settings (#8623)
- `d05ada256` feat(channel): per-channel switch to not charge failures without output
- `db1ea6e96` fix(logs): scope personal usage statistics to the authenticated user ID
- `2802c7a9e` fix(errors): redact network details from API responses and stored diagnostics
- `f895c2e77` fix(relay): base Claude and Bedrock stream retries and billing on delivered output
- `1e7d0932f` fix(auth): gate account emails and prevent email enumeration
- `75bc8dcf8` feat(web): add AstrLink one-click provider import for API keys
- `65e80c796` test(web): count the no-output charge switch in channel quick options (#8639)
- `1ed507031` fix(plugins): 修复豆包视频单张参考图丢失和百炼图片模型映射失败 (#8622)

#### 冲突文件与解决方案

| 文件 | 解决方案 |
| --- | --- |
| `common/utils.go` | 保留本地请求 ID 清理/渠道错误消息改写逻辑，并将结果包裹到上游新增的 `PublicErrorText` 中，以保留错误脱敏行为。 |
| `controller/plugin_native_e2e_test.go` | 采用上游 `openNativeRouteTestDB` 测试辅助函数；从 AutoMigrate 中移除 `UserGiftQuota`。 |
| `controller/user.go` | 采用上游邮箱验证码与防枚举逻辑（`verifiedEmail`、密码登录策略等）；保留本地注册时写入 `CreatedTime`、`LastLoginTime`、`LastLoginIp` 及登录信息更新等字段。 |
| `go.mod` | 采用上游 Go `1.26.12` 与依赖升级（brotli `1.2.7`、`klauspost/compress` `1.20.2`、`golang.org/x/*` 等），并在删除赠送额度代码后执行 `go mod tidy`。 |
| `go.sum` | 按上游依赖和 `go mod tidy` 结果更新。 |
| `model/checkin.go` | 删除赠送额度字段与发放逻辑，改为事务内直接增加 `User.Quota`；保留本地按 IP 限制签到、余额为负时奖励折半、缓存递增与低余额提醒恢复逻辑。 |
| `pluginkit/meta.go` | 合并上游只读路由支持（`read` 路由校验/构建/定义）与本地 billing-only 插件规则（SSE 校验、`BillingMeta`、`BillingOnly()`、`build` 路由成员校验等）。 |
| `pluginkit/v1.d.ts` | 采用上游 `NativeReadContext`/`NativeReadModel`/`NativeReadResponse`/`NativeReadRoute`/`NativeReadHook` 等类型，同时保留本地 `BillingMeta` 与 `requestRules.fixedPriceUnit` 声明。 |
| `service/relay_error.go` | 同时保留本地管理员 `user_agent` 日志字段与上游无输出流错误日志逻辑（`empty_failure` 及对应记录条件）。 |
| `web/src/features/auth/sign-up/components/sign-up-form.tsx` | 采用上游 Turnstile/邮箱验证重构后的注册表单结构，并保留本地按钮 `h-9` 高度样式。 |

#### 本次本地修改（赠送额度与有效期逻辑清理）

背景：确认上游 `upstream/main` 不存在赠送额度及赠送额度有效期逻辑，按本地要求移除该功能，同时保留充值与签到等本地特性。

- 删除文件：
  - `controller/gift_quota.go`
  - `model/gift_quota.go`
  - `model/gift_quota_test.go`
  - `setting/operation_setting/gift_quota_expiration_setting.go`
  - `setting/operation_setting/gift_quota_expiration_setting_test.go`
  - `web/src/features/profile/components/dialogs/gift-quota-history-dialog.tsx`
  - `web/src/features/profile/components/__tests__/gift-quota-history-dialog.test.tsx`
  - `web/src/features/system-settings/billing/gift-quota-expiration-section.tsx`
  - `web/src/features/system-settings/billing/gift-quota-expiration.ts`
  - `web/src/features/system-settings/billing/__tests__/gift-quota-expiration.test.ts`
  - `web/src/features/system-settings/billing/__tests__/gift-quota-expiration-i18n.test.ts`
  - `web/src/features/wallet/components/__tests__/wallet-stats-card.test.tsx`
- 后端调整：
  - 移除 `UserGiftQuota` 模型与 AutoMigrate 注册、`controller/user.go` 中的赠送额度返回字段、赠送额度历史接口与路由（`/gift-quota/history`）及访问令牌路由规则。
  - `model/user.go`、`model/user_cache.go` 恢复为直接读写 `User.Quota`。
  - `relay/common/billing.go`、`service/billing_session.go`、`service/funding_source.go`、`service/task_billing.go`、`model/task.go` 移除 `GiftQuotaAllocation` / `WalletQuotaAllocation` 及余额来源拆分，恢复纯钱包额度结算路径。
  - `model/topup_campaign.go`：活动奖励直接以 `User.Quota + bonus` 计入余额（保留 `MaxWalletQuota` 上限保护），事务成功后同步缓存并写日志；`topup_campaign_events` 继续记录各档位/当日奖励发放列。
  - `model/checkin.go`：签到奖励直接在事务内增加 `User.Quota`，保留本地 IP 签到、负余额折半、缓存递增和提醒恢复。
  - 测试：批量清理各 Go 测试中的 `UserGiftQuota` AutoMigrate；更新 `model/checkin_test.go`、`model/topup_campaign_test.go`、`controller/topup_callback_flow_test.go` 的额度断言与事件奖励统计，移除赠送额度有效期相关用例，新增钱包上限时奖励为 0 的回归场景。
- 前端调整：
  - 移除个人资料/钱包中的赠送额度余额、历史弹窗及类型字段，保留 `avatar_url` 等本地字段；个人中心与钱包描述恢复为 `Remaining quota`。
  - 移除系统设置中“赠送额度有效期”配置区块、默认值、类型、注册表和 7 种语言 i18n 键。
  - 充值活动规则与进度文案改为“奖励直接计入余额”，移除赠送额度消费顺序与过期说明。
  - 涉及文件：`web/src/features/profile/{api.ts,types.ts,i18n.ts,components/profile-header.tsx}`、`web/src/features/wallet/{types.ts,i18n.ts,components/wallet-stats-card.tsx}`、`web/src/features/system-settings/{billing/index.tsx,billing/section-registry.tsx,types.ts,i18n.ts}`、`web/src/features/topup-campaign/{components/campaign-rules.tsx,i18n.ts}`。
- 全量变更清单可用 `git diff --name-status 97466c8c7 e704f4c22` 追溯；合并提交包含上游新增文件（如 `common/error_fields.go`、`controller/plugin_read.go`、`model/database_error.go`、`model/quota_reminder.go`、`relaykit/relayconvert/kitutil/network_error.go`、`web/src/features/keys/lib/astrlink.ts` 等）。

#### 验证结果

- `go build ./...`：通过。
- `go test ./... -run '^$' -count=1`：全部 Go 包编译通过。
- `go test ./model -run 'TestUserCheckin|TestTopupCampaign|TestAuthCacheIntegrity' -count=1`：通过（`0.791s`）。
- `go test ./controller -run 'TestTopupCallbackFlow' -count=1`：通过（`2.164s`）。
- 前端受影响的 profile、wallet、system-settings/billing、topup-campaign、i18n 测试（排除使用 `node:test` 的 `checkin.test.ts` 等既有问题）：10 个测试文件、63 个用例通过。
- 修改的前端文件执行 `oxfmt` 格式化、`oxlint` 无报错；修改文件无新增 TypeScript 错误。
- 已知基线：全量 `bun check -b` 仍有本地分支既有的 108 个 TS 错误（43 个文件），以及 Vitest 中 `pricing-sync.test.tsx`（`getPageNumbers is not a function`）和 `checkin.test.ts`（`node:test` 用法）等既有失败，均与本次合并及赠送额度删除无关。
- 残留搜索：`UserGiftQuota|user_gift_quotas|GetUserQuotaBalance|GiftQuotaSource|GetTopupBonusGiftQuotaExpirationPolicy|GiftExpiration|GiftQuota` 在 Go 代码中无结果；全仓无赠送额度功能引用。
- `git diff --check`：通过，无空白错误。

#### 发布与工作流

- 版本：`v1.1.217`（在合并提交之后通过 `chore(release): bump version to v1.1.217` 更新 `VERSION`）
- 标签：`v1.1.217`（轻量 tag，打在版本提交上）
- 推送：`main_sunnchao` 分支与 `v1.1.217` tag（`0271d743f`）推送至 `origin`
- 工作流监测（tag 触发）：
  - `Release (Linux, macOS, Windows)` — run `50095154012`：首次运行三个平台的前端/后端构建均成功，但并发创建 GitHub Release 时 GitHub API 返回 500，导致 `Release` 步骤失败；使用 `gh run rerun 50095154012 --failed` 重跑后成功（Linux/macOS/Windows 全部任务成功，`v1.1.217` Release 已发布，包含 Linux amd64/arm64、macOS、Windows 可执行文件及对应 checksums 与 `THIRD-PARTY-LICENSES.md`）。
  - `Publish Docker image (Multi Registries, native amd64+arm64)` — run `50095154023`：成功（amd64/arm64 镜像构建推送与多架构 manifest 均成功）。
  - `Build Electron App` — run `50095154006`：成功（Windows 构建与 release 均成功）。

### 2026-12-19 — 合并 upstream/main 到 main_sunnchao（版本 v1.1.218）

#### 基本轨迹

- 合并提交：`1b11531f4` — `Merge upstream/main into main_sunnchao`
- 合并前本地 HEAD：`192755023`（`docs: record v1.1.217 workflow results in merge SOP`）
- 上游 HEAD：`bd900c868`（`feat(gemini): support gemini-helium thinking levels (#8689)`）
- merge-base：`1ed507031`
- 上一次上游同步：`e704f4c22`（将 `1ed507031` 合入本地 `97466c8c7`）
- 合并前本地独有提交（自上次同步以来）：
  - `2bc569a98` `docs: add merge SOP and upstream merge record`
  - `0271d743f` `chore(release): bump version to v1.1.217`
  - `192755023` `docs: record v1.1.217 workflow results in merge SOP`
- 上游新增提交：4 个，涉及 33 个文件，`+2245 / -353`
- 合并提交相对本地第一父提交：33 个文件，`+2245 / -353`

#### 上游提交清单（`1ed507031..bd900c868`）

- `f45ab1c2d` feat(plugins): let task routes collect misses and pass errors (#8434)
- `dcd91be65` fix(relaykit): accept flat custom tools and tool_choice in Chat-to-Responses conversion
- `014325359` feat(plugins): make plugin concurrency, parked limit and idle pool configurable
- `bd900c868` feat(gemini): support gemini-helium thinking levels (#8689)

#### 冲突文件与解决方案

| 文件 | 解决方案 |
| --- | --- |
| `middleware/auth.go` | 保留本地订阅专属分组放行校验（`service.IsGroupUnlockedBySubscription`），数据库异常继续返回 500 `abortWithOpenAiMessage`，未解锁时的 403 拒绝改为调用上游新增的 `abortTokenAuthMessage`，以兼容插件 `earlyNativeError` 早期错误格式定制。 |
| `pluginkit/meta.go` | 在 `metaFields` 白名单中同时保留上游新增的 `earlyNativeError` 与本地 `billing` 字段。 |
| `pluginkit/v1.d.ts` | 在 `Meta` 接口定义中同时保留上游新增的 `earlyNativeError` 及注释与本地 `billing?: {requestRules: {fixedPriceUnit: "request" | "image"}}` 声明。 |

#### 本次本地特性保留与复核说明

- 本次合并无新增或删除本地特性，也未涉及前端文件变更。
- 复核其余 7 个本地与上游重叠的自动合并文件（`common/init.go`、`middleware/utils.go`、`pkg/jsplugin/host.go`、`pluginkit/host.go`、`pluginkit/v1.md`、`pluginkit/v1.schema.json`、`relay/relay_task.go`），确认无语义冲突：
  - 保留本地环境默认值（`CRITICAL_RATE_LIMIT`、`GENERATE_DEFAULT_TOKEN`、`ERROR_LOG_ENABLED`）、自定义路由保留前缀（`/admin-tokens`、`/my-subscriptions`、`/tickets`）、`abortWithMidjourneyMessage` 用户日志格式、任务计费按 `info.UsingGroup` 传参以及 billing-only 插件文档与 Schema 声明。
  - 完整合入上游任务路由缺失收集（`missing: "collect"`）、结构化上游错误透传（`upstreamError: "structured"`）、早期原生认证错误格式化（`earlyNativeError`）、插件并发/驻留/空闲池环境变量配置（`PLUGIN_CONCURRENCY`、`PLUGIN_MAX_PARKED`、`PLUGIN_IDLE_POOL_SIZE`）、Chat-to-Responses 扁平自定义工具转换修复与 Gemini Helium 思考级别支持。
- 全量变更清单可用 `git diff --name-status 192755023 1b11531f4` 追溯。

#### 验证结果

- `pluginkit` 独立模块验证：`cd pluginkit && GOWORK=off go build ./... && GOWORK=off go test ./... -count=1`：通过（`2.600s`）。
- `relaykit` 独立模块验证：`cd relaykit && GOWORK=off go build ./... && GOWORK=off go test ./... -count=1`：全部包通过。
- `go build ./...`：通过。
- `go test ./... -run '^$' -count=1`：全部 Go 包编译通过。
- `go test ./middleware ./pkg/jsplugin ./plugins ./router -count=1`：全部通过（`middleware` `4.215s`、`pkg/jsplugin` `1.030s`、`plugins` `2.560s`、`router` `12.341s`）。
- `go test ./relay -count=1`：通过（`1.204s`）。
- `go test ./controller -run 'TestPresentTaskSubmission|TestExecuteTaskSubmission|TestImmediateTaskSettlementDatabase|TestStructuredTaskRetryDatabase|TestStructuredSubmitPreservesRetryPolicy|TestAcceptedSubmitStreamNeverRetries|TestRespondTaskSubmissionErrorWithoutCause' -count=1`：通过（`1.235s`）。
- `gofmt -w middleware/auth.go pluginkit/meta.go` 与 `git diff --cached --check`：通过，无格式与空白问题。

#### 发布与工作流

- 版本：`v1.1.218`（在合并记录提交之后通过 `chore(release): bump version to v1.1.218` 更新 `VERSION`）
- 标签：`v1.1.218`（轻量 tag，打在版本提交上）
- 推送：`main_sunnchao` 分支与 `v1.1.218` tag（`d255e26b5`）推送至 `origin`
- 工作流监测（tag 触发）：
  - `Release (Linux, macOS, Windows)` — run `50500147685`：一次性全部成功（Linux / macOS / Windows 三个平台构建与发布均成功，`v1.1.218` Release 已发布，包含 Linux amd64/arm64、macOS、Windows 可执行文件及对应 checksums 与 `THIRD-PARTY-LICENSES.md`）。
  - `Publish Docker image (Multi Registries, native amd64+arm64)` — run `50500147634`：一次性全部成功（amd64/arm64 镜像构建推送与多架构 manifest 均成功）。
  - `Build Electron App` — run `50500147584`：一次性全部成功（Windows 构建与 release 均成功）。

### 2026-12-24 — 合并 upstream/main 到 main_sunnchao（版本 v1.1.219）

#### 基本轨迹

- 合并提交：`72d3302a4` — `Merge upstream/main into main_sunnchao`
- 合并前本地 HEAD：`43195f3ff`（`feat: 新增多个代理路由并统一使用代理处理逻辑`）
- 上游 HEAD：`d59561fd6`（`fix(billing): settle failed generations using upstream usage`）
- merge-base：`bd900c868`
- 上一次上游同步：`1b11531f4`（将 `bd900c868` 合入本地 `192755023`）
- 合并前本地独有提交（自上次同步以来）：
  - `d75163613` `docs: record v1.1.218 upstream merge in merge SOP`
  - `d255e26b5` `chore(release): bump version to v1.1.218`
  - `f065149cf` `docs: record v1.1.218 workflow results in merge SOP`
  - `af3609ab2` `feat: 添加停用API端点的处理逻辑并更新代理配置`
  - `a49794932` `docs: 更新 API 禁用提示信息为中英双语`
  - `43195f3ff` `feat: 新增多个代理路由并统一使用代理处理逻辑`
- 上游新增提交：36 个，涉及 216 个文件，`+10984 / -2305`
- 合并提交相对本地第一父提交：215 个文件，`+11052 / -2343`

#### 上游提交清单（`bd900c868..d59561fd6`）

- `712452ffe` fix(relay): accept RFC 4648 base64 variants and return 400 for invalid media input
- `a301bc17d` feat(plugins): support Alibaba speech transcription and per-field duration limits
- `74c0c729f` chore(plugins): bump Vidu to 1.2.1 and cover watermark handling
- `820c4e6bc` ci: verify plugin marketplace sync before publishing releases
- `caedc72f9` fix(billing): 保证订阅退款事务原子性，避免重复退款及 SQLite 写锁超时 (#8713)
- `0fb8bc033` fix(release): 修复 Linux amd64 发布包在无 AVX 的 CPU 上启动崩溃 (#8732)
- `ecb04deef` fix(billing): 防止结算时钱包或订阅已扣款但令牌未更新 (#8733)
- `e1f6cc414` fix(channel): create missing group maps when rebuilding the channel cache (#8675)
- `7ff301fbe` fix(auth): 绑定与登录共用一次性验证码校验 (#8734)
- `81ccb574d` fix(billing): 按 Gemini 原生响应中的成品图数量结算 (#8736)
- `69b6fd004` fix(channel): 按管理权限返回渠道配置，隐藏短密钥 (#8735)
- `fe1d2e19c` fix(gemini): preserve reserved image charges on client disconnect (#8759)
- `eacc5ef50` fix(billing): apply the configured per-request price to audio usage (#8760)
- `cfa2d8fc3` fix(topup): unify credited quota calculation and stop scaling Creem amount (#8513)
- `48b80d5d8` fix(gemini): normalize inline Base64 before forwarding non-pass-through requests
- `850ada42c` fix(billing): reject wallet reservations based on stale Redis balances (#8761)
- `8ee27c64a` feat(plugins): normalize inline media and gate Base64 reads by instance
- `8f7a9d3f3` fix(accounting): drain pending batch updates before shutdown (#7658)
- `ad1988f70` fix(stripe): retry failed payment fulfillment without duplicate credits (#8766)
- `9e6e9e77e` feat(claude): support opus 5.6 and sonnet 5.6 thinking capabilities (#8727)
- `96fbc6bb1` feat(plugins): share model matching and support re: in request plugin scopes
- `7a6baa0cb` fix(users): prevent the subscription table from shrinking in the drawer (#8768)
- `1e4ca0b24` test: derive expired auth flow fixture from cleanup retention constant (#6767)
- `159636f1d` fix(plugin): send sampleCount instead of numberOfVideos in google veo requests (#7311)
- `e45011db1` feat: allow reverting token group back to follow user group (#7449)
- `73d610e31` fix(topup): preserve exact token credits across checkout and manual fulfillment (#8765)
- `ba83a025c` fix(stripe): align Checkout charges with discounts and token quantities (#8767)
- `eeed74f5f` fix(compose): allow three minutes for graceful shutdown
- `e608ed091` fix(pancake): retry paid webhooks when order lookup fails (#8775)
- `97eef98d8` fix(billing): honor OpenAI Responses tool_usage web search counts (#8511)
- `b373c5fee` fix(billing): settle Imagen and Jimeng charges by delivered images (#8774)
- `bce0802e6` refactor(billing): share Responses web search accounting across JSON and SSE (#8783)
- `11976406b` fix(topup): align payment quotes and order amounts across providers (#8784)
- `3ed5604e3` fix(accounting): isolate failed batch writes and drain pending charges on shutdown (#8782)
- `bd43861af` feat(channel): add OpenCode provider (#8751)
- `d59561fd6` fix(billing): settle failed generations using upstream usage

#### 冲突文件与解决方案

| 文件 | 解决方案 |
| --- | --- |
| `.github/workflows/docker-build.yml` | 保留本地多仓库（Docker Hub + GHCR）原生 amd64/arm64 构建发布流程；不引入上游 `plugin-sync`、`calciumion/new-api` 与 `cosign` 步骤（因本地含 `sunburst`、`xai` 图片扩展与 `pluginkit/v1.*` `billing` 扩展，与官方插件市场逐字节校验必失败）。 |
| `common/utils.go` | 同时保留上游 `context` 导入及 `WaitForShutdown` 辅助函数，与本地 `regexp` 导入、错误清理正则变量及 `MessageWithRequestId`（外包 `PublicErrorText`）。 |
| `controller/topup_waffo_pancake.go` | 保留 `errors` 与 `operation_setting` 导入；采用上游 `checkedTopUpQuantity`、`quantity.payMoney`、`quantity.pendingOrder`、`formatWaffoPancakeAmount` 与 `handleWaffoPancakeOrderCompleted`（含查询失败返回 503 重试）；保留本地 USD 换算辅助函数及 `CreateWaffoPancakeSubscriptionProduct`、`RequestWaffoPancakePay` 的 USD 金额转换，并在 `CompleteSubscriptionOrder` 调用中保留第 5 参数 `c.ClientIP()`。 |
| `logger/logger.go` | 采用上游 `sync/atomic`、`logCount atomic.Uint64`、移除 `setupLogWorking` 及原子轮转触发；保留本地按小时轮转变量、`startHourlyRotation()` 与 `rotateLogFile()`。 |
| `model/subscription.go` | 采用上游 `PostConsumeSubscriptionQuota` 与 `postConsumeUserSubscriptionDeltaTx`（含 `lockForUpdate` 原子退款事务），并在其中保留本地小时/日/周/月 4 项限额计数器更新（`max(..., 0)`）；保留本地 `AdminUserSubscriptionOverview` 与 `AdminListAllUserSubscriptions`、`SettleSubscriptionQuota` 的 4 项限额更新及 `CompleteSubscriptionOrder` 第 5 参数 `clientIP` / 续费分支。 |
| `model/topup.go` | 采用上游 `CreditQuota` / `FractionalUnits` / `CheckoutMoney` 字段、`creditedQuota()`、`PaymentAmount()`、`FindTopUpByTradeNo()` 与 Stripe `Recharge` 幂等逻辑；保留 `PaymentProvider` 列宽 `varchar(150)`；在 6 处充值完成路径保留 `GrantTopupCampaignBonus`（其中 Stripe 置于 `if quota == 0 { return nil }` 之后防止重试重复发奖，`ManualCompleteTopUp` 保持 `topUp` 在事务外声明），并在 `RechargeWaffoPancake` 保留 4 参数 `RecordLog`。 |
| `pluginkit/v1.schema.json` | 合并上游 `media-read@1`、更新后的 `scope` 描述、`maxSeconds` 与 `allOf` 规则、`media.normalize`、`media.reencode.force` 与本地顶层 `billing` 字段定义。 |
| `service/billing_session.go` | 采用上游重构后的原子 `Settle`（`settlementDelta`、`commitErr`、`RealtimeCommitUnknown`、`GetPreConsumedQuota()`、`s.funding.Settle(delta, settlementToken(s.relayInfo))`，移除非原子独立令牌扣减）；保留本地按次订阅不累加 `SubscriptionPostDelta` 的守卫条件。 |
| `service/funding_source.go` | 将 `SubscriptionFunding.Settle` 签名对齐为 `Settle(delta int, token *model.SettlementToken) error`；保留本地 `usingGroup`、`BillingMode` 等字段及 6 参数 `PreConsumeUserSubscription`；按次订阅结算时保持订阅不调差额并调用 `model.SettleTokenQuota(delta, token)` 结算 API 令牌差额。 |
| `service/quota.go` | `PreWssConsumeQuota` 保留上游 `GetBillingModelName()` 与 `PriceData.ModelRatio` 优先取值，并保留本地 `completionRatio`、`ContextKeyBackupAutoGroup` 与 `QuotaInfo.CompletionRatio`；`PostWssConsumeQuota` 清理合并产生的重复变量声明，采用上游 `GetAudioRatio(modelName)` 并同时传入 `ModelPrice` 与 `CompletionRatio`；`PostAudioConsumeQuota` 同时传入 `ModelPrice` 与 `CompletionRatio`。 |

#### 合并后适配与复核说明

- `model/quota_settlement.go`：新增 `SettleTokenQuota(delta int, token *SettlementToken) error`，供按次订阅（预扣时已记 1 次订阅消耗）在结算阶段仅原子结算非 Playground API 令牌差额。
- `controller/topup_waffo_pancake_test.go`：更新本地 `TestWaffoPancakeCNYTopUp_ConvertsFeeAdjustedDisplayAmountToUSD` 以适配上游移除 `getWaffoPancakePayMoney` 及 `formatWaffoPancakeAmount` 双返回值签名。
- `.github/workflows/release.yml` 与 `.github/workflows/electron-build.yml`：移除 `plugin-sync` job 及对应 `needs: plugin-sync`，保留 `release.yml` 中上游 Linux amd64 无 AVX 启动修复（`CGO_ENABLED=0`、`GOAMD64=v1`、`qemu-x86_64 -cpu Westmere` 验证）。
- `plugins/builtin_plugins_test.go`：移除冗余的本地 `responsesModels` 预过滤，直接遍历 `plugin.Meta.Models` 以完整执行上游对未声明模型的 `assert.False(t, claimed, model)` 校验。
- `service/billing_session_test.go`：新增 `TestBillingSessionRequestSubscriptionSettlesTokenOnly`，覆盖按次订阅下正/负结算差额保持订阅已用数为 `1`、`SubscriptionPostDelta == 0`，同时正确更新令牌 `RemainQuota` 与 `UsedQuota`。
- `web/src/features/keys/components/api-keys-mutate-drawer.tsx`：修复上游 `e45011db1` 与本地 `DEFAULT_GROUP = 'default'` 的语义冲突，将 `Follow user group` 选项值设为 `''`（并移除该文件未使用的 `DEFAULT_GROUP` 导入），保留新建密钥默认分组 `'default'` 的本地行为。
- `web/src/features/channels/components/channels-columns.tsx`：移除本次合并触及文件中既有的重复 `import { toIntlLocale } from '@/i18n/languages'`。
- 其余自动合并重叠文件（如 `common/init.go`、`controller/topup_stripe.go`、`main.go`、`pluginkit/meta.go`、`pluginkit/v1.d.ts`、`setting/billing_setting/builtin_billing.go`、`setting/billing_setting/tiered_billing.go`、`service/text_quota_test.go`、`web/src/i18n/static-keys.ts`、`web/src/i18n/locales/*.json`）均已复核无冲突或语义回退。
- 全量变更清单可用 `git diff --name-status 43195f3ff 72d3302a4` 追溯。

#### 验证结果

- `gofmt` 与 `git diff --check`：通过；全仓无冲突标记、无未跟踪临时文件。
- 独立模块：`pluginkit` 与 `relaykit` 的 `GOWORK=off go build ./... && GOWORK=off go test ./... -count=1` 全部通过（`pluginkit` `4.587s`，`relaykit` 全部子包通过）。
- 根模块编译：`go build ./... && go test ./... -run '^$' -count=1` 全部通过。
- 定向 Go 测试（均在 SQLite 测试库下运行；本次未对真实 MySQL / PostgreSQL 实例执行联调）：
  - `go test ./common ./logger ./plugins ./setting/billing_setting -count=1`：通过（`common` `1.483s`、`plugins` `1.522s`、`setting/billing_setting` `0.871s`）。
  - `go test ./model -run 'Test.*TopUp|Test.*Subscription|Test.*Reserve|Test.*Settlement|Test.*PaymentMethod|Test.*Checkin|Test.*Campaign|Test.*ChannelCache' -count=1`：通过（`1.087s`）。
  - `go test ./service -run 'Test.*Billing|Test.*Quota|Test.*Subscription|Test.*Task|Test.*Waffo|Test.*Responses|Test.*WaitBillingRefunds' -count=1`：通过（`1.939s`）。
  - `go test ./controller -run 'Test.*Waffo|Test.*Pancake|Test.*Stripe|Test.*TopUp|Test.*Payment|Test.*Channel|Test.*Relay|Test.*TaskPlugin' -count=1`：通过（`9.698s`）。
- 前端校验：
  - 7 个 `web/src/i18n/locales/*.json` 均解析通过（各 7854 个翻译键）。
  - `cd web && bunx oxlint src/features/channels/components/channels-columns.tsx src/features/wallet/index.tsx src/features/wallet/types.ts src/features/pricing/types.ts src/i18n/static-keys.ts`：0 errors、2 warnings（`wallet/index.tsx` 既有注释掉的 `SubscriptionPlansCard` 与 `handleSubscriptionAvailabilityChange`）。
  - `cd web && bunx vitest run src/features/wallet src/features/keys/components/__tests__/api-keys-mutate-drawer.test.tsx src/features/request-processing`：7 个测试文件、48 个用例全部通过。
  - `cd web && DISABLE_ESLINT_PLUGIN='true' bun run build`：构建通过（`7.47s`）。
- 已知基线（未由本次合并引入，本次未改动）：
  - `web/src/features/keys/components/api-keys-columns.tsx`：`ApiKeyTimestampCell` 重复导入（`HEAD` 既有，导致 `api-key-listing.test.tsx` 转换失败）。
  - `web/src/features/keys/components/__tests__/api-key-group-route-cell.test.tsx`：使用 `node:test` 且缺少 `happy-dom`（`HEAD` 既有）。
  - `web/src/features/keys/components/api-keys-mutate-drawer.tsx`：`form.watch('group')` 的 `react(incompatible-library)` 与 `key={`${group}-${index}`}` 的 `react(no-array-index-key)`（均为 `HEAD` 既有）。

#### 发布与工作流

- 版本：`v1.1.219`（在合并记录提交之后通过 `chore(release): bump version to v1.1.219` 更新 `VERSION`）
- 标签：`v1.1.219`（轻量 tag，打在版本提交上）
- 推送：`main_sunnchao` 分支与 `v1.1.219` tag（`606b3f9be`）推送至 `origin`
- 工作流监测（tag 触发）：
  - `Release (Linux, macOS, Windows)` — run `51609018898`：部分成功。`Linux Release`（4m57s，含 amd64 无 AVX Westmere 启动校验、arm64、checksums 与 `THIRD-PARTY-LICENSES.md`）与 `Windows Release`（4m45s，含 `.exe` 与 checksums）均一次性成功并已发布至 `v1.1.219` Release；`macOS Release` 首次（job `159516321829`）与 `gh run rerun 51609018898 -R sunnchao/new-api --failed` 重跑（job `159525248474`）均因 GitHub 托管 macOS arm64 runner 容量不足未分配到机器（`steps: 0`，15 分钟后 `cancelled`，报错 `The job was not acquired by Runner of type hosted even after multiple attempts`），待 GitHub runner 容量恢复后可再次执行 `gh run rerun 51609018898 -R sunnchao/new-api --failed` 补齐 macOS 产物。
  - `Publish Docker image (Multi Registries, native amd64+arm64)` — run `51609018842`：一次性全部成功（arm64 4m16s、amd64 5m40s 镜像构建推送与 Docker Hub / GHCR 多架构 manifest 均成功）。
  - `Build Electron App` — run `51609018835`：一次性全部成功（Windows 构建 8m15s 与 release 均成功）。

### 2026-12-26 — 合并 upstream/main 到 main_sunnchao（版本 v1.1.220）

#### 基本轨迹

- 合并提交：`e300e73b7` — `Merge upstream/main into main_sunnchao`
- 合并前本地 HEAD：`cfd7d8650`（`chore(config): increase default RELAY_IDLE_CONN_TIMEOUT to 180`）
- 上游 HEAD：`9f90e3368`（`perf(ci): skip unrelated frontend checks and run Vitest in parallel shards (#8810)`）
- merge-base：`d59561fd6`
- 上一次上游同步：`72d3302a4`（将 `d59561fd6` 合入本地 `43195f3ff`）
- 合并前本地独有提交（自上次同步以来）：
  - `1fafe8670` `docs: record v1.1.219 upstream merge in merge SOP`
  - `606b3f9be` `chore(release): bump version to v1.1.219`
  - `de7910ed4` `docs: record v1.1.219 workflow results in merge SOP`
  - `cfd7d8650` `chore(config): increase default RELAY_IDLE_CONN_TIMEOUT to 180`（合并前工作区原有未提交改动，按协调者决定单独提交并纳入本次发布）
- 上游新增提交：11 个，涉及 54 个文件，`+2537 / -682`
- 合并提交相对本地第一父提交：54 个文件，`+2537 / -682`

#### 上游提交清单（`d59561fd6..9f90e3368`）

- `cf85b18b4` fix(dashboard): bound shutdown and cancel pending dashboard writes (#8801)
- `370cdc909` fix(openai): emit message_start exactly once for Claude streams
- `26f9a1c80` chore(deps): bump moejs to v0.2.0-alpha.6 and moego to v0.1.0-alpha.6 (#8802)
- `4ad62ad84` fix(relay): 修复 Chat 转 Messages 的流式事件和工具调用历史转换 (#8803)
- `faad5a136` fix(relay): 正确返回 Responses 流中的上游错误 (#8386)
- `dea1ad314` fix(relaykit): 避免将 Responses 推理内容重复写入 Chat 正文 (#8642)
- `9cf7a50d0` fix(relaykit): 补齐 Responses 缓冲终帧遗漏的正文和工具调用 (#8804)
- `2f085577c` fix(relay): 保留 Claude 多段思考并在明确结束时补齐 Chat 停止原因 (#8805)
- `6190ceaf7` fix(relaykit): 仅向 OpenRouter 的 Claude 模型转发缓存标记 (#6691)
- `7c2758ead` fix(relaykit): 修正 Responses 转 Chat 的 JSON Schema 包装 (#8806)
- `9f90e3368` perf(ci): skip unrelated frontend checks and run Vitest in parallel shards (#8810)

#### 冲突文件与解决方案

| 文件 | 解决方案 |
| --- | --- |
| `relaykit/types/error.go` | 在 `NewAPIError` 结构体中同时保留本地 `preserveMessage` 字段与上游新增的 `localError`、`clientDetail` 字段，其余两侧改动（本地 `SetMessage` 同步 `OpenAIError.Message` 与错误过滤逻辑、上游 `unsafePublicErrorField`、`localError` 豁免/分类校验与 `ErrOptionWithClientDetail`/`ForClient`）完整共存。 |

#### 合并复核说明

- 本次合并无新增或删除本地特性，也未涉及 `web/src/i18n/` 文案或 React 组件变更（前端仅变更 `web/vitest.config.ts`）。
- 复核其余 6 个自动合并重叠文件（`controller/relay.go`、`go.mod`、`go.sum`、`main.go`、`relay/common/relay_info.go`、`relaykit/dto/openai_response.go`）及 `service/responses_usage.go`（按计费规则门禁已通读 `.agents/rules/billing.md`），确认无语义冲突：
  - `controller/relay.go`：策略/错误日志继续记录 `newAPIError`（保留本地 `model.RecordErrorLog` 与 `user_agent` 逻辑），客户端 SSE/JSON/WebSocket 响应改为输出 `clientErr := newAPIError.ForClient()`；保留本地 `TokenBackupGroup` 与 `HandleGroupRatio` 调整。
  - `go.mod` / `go.sum`：升级 `moego` 至 `v0.1.0-alpha.6`、`moejs` 至 `v0.2.0-alpha.6`，其余本地依赖版本不变。
  - `main.go`：保留本地 `configureTrustedProxies`，合入上游 `model.StartQuotaDataUpdater()` 及 5s 看板关闭超时控制。
  - `relay/common/relay_info.go`：保留本地 `SubscriptionBillingMode`，合入上游 `EnsureClaudeConvertInfo()`。
  - `relaykit/dto/openai_response.go`：保留本地 `OpenAIError.Status` 解析，合入上游 `MarkIncomplete`、`StatusString`、`FailureType`、`IsFailure`。
  - `service/responses_usage.go`：复用 `response.StatusString()` 与 `event.IsFailure()`，未改变计费语义。
- 全量变更清单可用 `git diff --name-status cfd7d8650 e300e73b7` 追溯。

#### 验证结果

- `gofmt -l`（所有修改的 `.go` 文件）与 `git diff --cached --check`：通过，无格式或空白错误，无残留冲突标记。
- 独立模块：`pluginkit`（`4.501s`）、`relaykit`（含 `relaykit/types` `0.299s` 等全部子包）、`tokenkit`（`0.624s`）的 `GOWORK=off go build ./... && GOWORK=off go test ./... -count=1` 全部通过。
- 根模块编译：`go build ./... && go test ./... -run '^$' -count=1` 全部通过。
- 定向 Go 测试（均在 SQLite 测试库下运行；本次无 schema/migration 变更，未连接真实 MySQL / PostgreSQL 实例）：
  - `go test ./relay/channel/claude ./relay/channel/openai ./relay/common ./relay/helper ./plugins ./pkg/jsplugin -count=1`：全部通过（`claude` `0.710s`、`openai` `0.898s`、`common` `0.391s`、`helper` `3.481s`、`plugins` `1.322s`、`pkg/jsplugin` `0.441s`）。
  - `go test ./model -run 'TestDashboardShutdownDuringPeriodicSave|TestGetFlowQuotaDataUsesQuotaDataRoleSpecificDimensions|TestLogQuotaDataSplitsRowsByUseGroupTokenChannelAndNode' -count=1 -v`：通过（`0.729s`）。
  - `go test ./service -run 'TestResponseConverterFacades|TestStreamResponseConverterFacades|TestRequestConverterFacade' -count=1 -v` 与 `Test.*Convert|Test.*Responses|Test.*Billing|Test.*Quota`：全部通过（`0.805s` / `1.317s`）。
  - `go test ./controller -run 'Test.*Relay|Test.*TaskPlugin|Test.*Native' -skip 'TestRelayKeepAlive' -count=1`：通过（`2.684s`）。
  - `go test . -count=1`：通过（`0.822s`）。
- 已知基线（未由本次合并引入，本次未改动）：
  - `go test ./controller` 中 `TestRelayKeepAlivePreservesValidationErrors` 与 `TestRelayKeepAliveHonorsStreamSettings/ping_disabled` 在本地 `controller/relay.go:127` 调用 `model.RecordErrorLog` -> `common.RedisHGetObj`（`common/redis.go:167`，测试未初始化 Redis，`common.RDB == nil`）时发生空指针 panic（本次合并未改动该调用路径）。
- 国际化与前端校验：
  - `common/log_text.zh-CN.json` JSON 解析通过。
  - `cd web && bunx oxfmt -c .oxfmtrc.json --check vitest.config.ts && bunx oxlint vitest.config.ts`：通过（0 warnings、0 errors）。
  - `cd web && bunx vitest run --project forks src/features/errors/__tests__/general-error.test.tsx src/features/task-plugins/__tests__/plugin-icon-file.test.ts`：2 个测试文件、17 个用例通过。
  - `cd web && bunx vitest run --project dom src/features/wallet/__tests__/copy.test.tsx`：1 个测试文件、4 个用例通过。

#### 发布与工作流

- 版本：`v1.1.220`（在合并记录提交之后通过 `chore(release): bump version to v1.1.220` 更新 `VERSION`）
- 标签：`v1.1.220`（轻量 tag，打在版本提交上）
- 推送：`main_sunnchao` 分支与 `v1.1.220` tag（`fd123a525`）推送至 `origin`
- 工作流监测（tag 触发）：
  - `Release (Linux, macOS, Windows)` — run `51887115733`（https://github.com/sunnchao/new-api/actions/runs/51887115733）：部分成功。`Linux Release`（job `160419759107`，5m23s，含 amd64 无 AVX 启动校验、arm64、checksums 与 `THIRD-PARTY-LICENSES.md`）与 `Windows Release`（job `160419759478`，6m56s，含 `.exe` 与 checksums）均一次性成功并已发布至 `v1.1.220` Release（https://github.com/sunnchao/new-api/releases/tag/v1.1.220）；`macOS Release`（job `160419759323`）因 GitHub 托管 macOS arm64 runner 容量不足未分配到机器（`steps: 0`，于 `2026-12-26T03:12:30Z` 满 15 分钟后 `cancelled`，报错 `The job was not acquired by Runner of type hosted even after multiple attempts`，附注 `Due to capacity constraints, jobs targeting macOS arm64 runners may experience longer queue times.`），待 GitHub runner 容量恢复后可执行 `gh run rerun 51887115733 -R sunnchao/new-api --failed` 补齐 macOS 产物。
  - `Publish Docker image (Multi Registries, native amd64+arm64)` — run `51887115798`（https://github.com/sunnchao/new-api/actions/runs/51887115798）：一次性全部成功（arm64 4m56s、amd64 6m30s 镜像构建推送与 Docker Hub 多架构 manifest 22s 均成功）。
  - `Build Electron App` — run `51887115746`（https://github.com/sunnchao/new-api/actions/runs/51887115746）：一次性全部成功（Windows 构建 8m04s 与 release 9s 均成功）。

### 2026-12-27 — 合并 upstream/main 到 main_sunnchao（版本 v1.1.222）

#### 基本轨迹

- 合并提交：`ba69058c7` — `Merge upstream/main into main_sunnchao`
- 合并前本地 HEAD：`bcf8e1787`（`chore(release): bump version to v1.1.221`）
- 上游 HEAD：`dd24eaedb`（`fix(web): keep ComboboxInput dropdown clear of input in mobile viewports (#8830)`）
- merge-base：`9f90e3368`
- 上一次上游同步：`e300e73b7`（将 `9f90e3368` 合入本地 `cfd7d8650`）
- 合并前本地独有提交（自上次同步以来）：
  - `a50ea7793` `docs: record v1.1.220 upstream merge in merge SOP`
  - `fd123a525` `chore(release): bump version to v1.1.220`
  - `fd294ab0c` `docs: record v1.1.220 workflow results in merge SOP`
  - `7b4e06e6c` `feat(usage-logs): show cache hit rate to admins and hide request IP from non-admins`
  - `2ad1ccc2a` `feat(billing): refine visual pricing editor with per-image rules and add 8K image billing`
  - `bcf8e1787` `chore(release): bump version to v1.1.221`
- 上游新增提交：24 个，涉及 117 个文件，`+5336 / -547`
- 合并提交相对本地第一父提交：118 个文件，`+5356 / -562`

#### 上游提交清单（`9f90e3368..dd24eaedb`）

- `39be81d53` fix(relay): validate Claude tool completion and preserve Responses stream outcomes (#8811)
- `d95323c26` fix(relaykit): preserve Messages cache hints on OpenRouter Chat (#5991)
- `6dc37c482` feat(claude): preserve cache_control in OpenAI chat conversion (#8297)
- `d95c05659` fix(relaykit): preserve cache controls across OpenAI conversions (#8376)
- `78a63db1d` fix(relaykit): translate explicit Responses cache boundaries for native Claude (#8382)
- `b0bd33edb` fix(relaykit): translate Messages cache boundaries for supported OpenAI endpoints (#8817)
- `6a39352e3` feat(relay): optionally derive OpenAI prompt cache keys from Claude sessions (#4150)
- `ebecf2be2` fix(relaykit): preserve prompt cache boundaries across Claude and OpenAI conversions (#8820)
- `47c245266` fix(audio): accept mp3 files that end inside a frame (#8827)
- `6b4273959` chore(deps-dev): bump http-cache-semantics in /electron (#8731)
- `1a9a215e7` fix(relaykit): avoid double audio/ prefix in input_audio MIME types (#8143)
- `cc37ebce7` fix(relay): preserve Gemini and Ollama truncation reasons with tool calls (#8779)
- `32ce8e991` perf(model): eliminate per-request priority map/sort and per-bucket cache sorts (#8560)
- `1f8965e57` fix(web): use existing translation keys for untranslated console labels (#8643)
- `c5f9217ba` fix(web): show channel type names in the model bound channels table (#8653)
- `c37c02cfe` chore(deps-dev): bump vitest from 5.0.4 to 5.1.2 in /web (#8663)
- `75c398569` fix(responses-ws): exclude metadata events from TTFT (#8771)
- `039c840a0` fix(channel-test): honor the Responses policy for automatic Chat tests (#8661)
- `45b004dd4` fix(web): recompute notification unread count when announcements are marked read (#8697)
- `3597697de` fix(relaykit): preserve refusal history and enforce cache boundary loss policies (#8824)
- `c88f604e4` fix(billing): apply DeepSeek off-peak rates on Chinese public holidays (#8818)
- `2b3f3b41e` fix(web): prevent storage of dashboard HTML (#8625)
- `87b5d00d0` fix(relay): 修复任务预扣费本机错误被误判为上游失败并触发重试的问题 (#8807)
- `dd24eaedb` fix(web): keep ComboboxInput dropdown clear of input in mobile viewports (#8830)

#### 冲突文件与解决方案

| 文件 | 解决方案 |
| --- | --- |
| `pkg/billingexpr/run.go` | 同时保留本地 `resolveRequestImageCount` 与上游更新后的 `timeInZone(now time.Time, tz string) time.Time` 签名及 `Asia/Shanghai` 快速路径；并将 `runProgram` 中本轮统一的 `now` 传入 `applyRequestPricingRules`。 |
| `web/src/features/pricing/lib/billing-expression/parser.ts` | 在 `checkExpressionTypes` 中同时保留上游 `holiday("CN")` 字面量与布尔返回类型校验，以及本地 `group()` 与 `apply_request_rules(base, payload)` 的类型校验。 |
| `web/src/features/system-settings/models/request-simulation.tsx` | 保留本地 `split`、`usesImageCount`（含 `requestRuleUsesImageCount`）与 `usesTokenGroup`（含 `requestRuleUsesTokenGroup`），并采用上游对 `booleanFields` 的 `useMemo` 包裹。 |

#### 合并后适配与复核说明

- `pkg/billingexpr/request_rules.go`：适配上游 `timeInZone(now time.Time, tz string)` 签名变更；保持导出的 `ApplyRequestPricingRules` 签名不变（内部传入 `time.Now()`），并新增未导出 `applyRequestPricingRules` 供 `runProgram` 传入单次求值共享的 `now`，保证同一求值内所有时间/节假日谓词使用同一时刻。
- 按计费规则门禁已通读 `.agents/rules/billing.md` 与 `pkg/billingexpr/expr.md`；本次未修改或删除已有本地特性。
- 复核其余自动合并重叠文件（`controller/channel-test.go`、`controller/relay.go`、`pkg/billingexpr/compile.go`、`pkg/billingexpr/expr.md`、`relay/common/relay_info.go`、`relaykit/dto/openai_response.go`、`relaykit/relayconvert/request_registry_test.go`、`service/error.go`、`setting/billing_setting/builtin_billing.go`、`setting/billing_setting/builtin_billing_test.go`、`web/src/features/channels/components/dialogs/param-override-editor-dialog.tsx`、`web/src/features/pricing/lib/billing-expression/{display,runtime,types,visual}.ts`、`web/src/features/system-settings/models/tiered-pricing-editor.tsx`、`web/src/i18n/locales/*.json`），确认本地定制（按图规则、`8K` 图片模板、`group()`、`gpt-image-2.5-sunburst * image_count`、订阅计费字段、错误日志与 `user_agent`、备用分组、任务本机错误标记等）与上游改动（`holiday("CN")`、Claude prompt cache key、OpenAI/Claude/Responses 缓存边界转换、Automatic Chat 遵循 Responses 策略等）完整共存。
- 全量变更清单可用 `git diff --name-status bcf8e1787 ba69058c7` 追溯。

#### 验证结果

- `gofmt -w pkg/billingexpr/run.go pkg/billingexpr/request_rules.go` 与 `git diff --cached --check`：通过，无冲突标记、无空白错误、无未跟踪临时文件。
- 独立模块：
  - `cd relaykit && GOWORK=off go build ./... && GOWORK=off go test ./... -count=1`：全部包通过（`dto` `0.321s`、`relayconvert` `0.348s`、`gemini_chat` `0.900s`、`oai_chat` `0.580s`、`oai_responses` `0.493s`、`types` `0.387s` 等）。
  - `cd pluginkit && GOWORK=off go build ./... && GOWORK=off go test ./... -count=1`：通过（`2.492s`）。
- 根模块编译：`go build ./... && go test ./... -run '^$' -count=1`：全部包编译通过。
- 定向 Go 测试（均在 SQLite 测试库下运行；本次无 schema/migration 变更，未连接真实 MySQL / PostgreSQL 实例）：
  - `go test ./pkg/billingexpr ./setting/billing_setting ./common ./middleware ./relay/channel/claude ./relay/channel/ollama ./relay/channel/openai ./relay/common ./relay/helper -count=1`：全部通过（`pkg/billingexpr` `0.474s`、`setting/billing_setting` `1.061s`、`common` `1.648s`、`middleware` `2.440s`、`claude` `0.976s`、`ollama` `0.977s`、`openai` `1.109s`、`relay/common` `0.674s`、`relay/helper` `3.806s`）。
  - `go test ./model -run 'TestChannel|TestCache|TestLogFormat|TestPriority|TestConstraint' -count=1`：通过（`0.760s`）。
  - `go test ./service -run 'Test.*Error|Test.*Task|Test.*Responses|Test.*Billing|Test.*Quota|Test.*Convert' -count=1`：通过（`1.711s`）。
  - `go test ./controller -run 'Test.*Channel|Test.*TaskPlugin|Test.*ResponsesWebsocket|Test.*Relay' -skip 'TestRelayKeepAlive' -count=1`：通过（`4.150s`）。
  - `go test ./relay -skip 'TestImageHelperStreamingBillsOnceAfterFinalUsage' -count=1`：通过（`0.964s`）。
  - `go test . -count=1`：通过（`1.277s`）。
- 国际化与前端校验：
  - 7 个 `web/src/i18n/locales/*.json`（各 7885 个键、0 重复键）与 `common/log_text.zh-CN.json`（879 个键、0 重复键）JSON 解析通过。
  - `cd web && bunx oxfmt -c .oxfmtrc.json --check <8 core billing/override files>`：全部通过（`446ms`）。
  - `cd web && bunx oxlint <14 changed frontend files>`：冲突解决文件（`parser.ts`、`request-simulation.tsx`）与 `runtime.ts`、`display.ts`、`types.ts`、`visual.ts`、`param-override-editor-dialog.tsx` 均为 0 errors / 0 warnings；其余文件存在 4 条既有 error（见下方基线）。
  - `cd web && bunx vitest run <8 affected test files>`（使用已安装 `vitest v5.0.4`）：8 个测试文件、225 个用例全部通过（`43.85s`）。
  - `cd web && DISABLE_ESLINT_PLUGIN='true' bun run build`：构建通过（`11.8s`）。
- 已知基线（均未由本次合并引入，本次未改动）：
  - `relay/image_handler_test.go` 的 `TestImageHelperStreamingBillsOnceAfterFinalUsage`：`sqlite.Open(":memory:")` 未配置 `SetMaxOpenConns(1)`，导致跨连接/异步写入报 `no such table: users`（`image_handler_test.go` 与 `image_handler.go` 在本次合并中均未变动）。
  - `controller` 的 `TestRelayKeepAlive` 相关用例在无 Redis 测试环境下的既有空指针问题（同 `v1.1.220` 基线）。
  - `oxlint` 在未改动的既有行报 4 条 error：`user-subscriptions-dialog.tsx`（`preserve-manual-memoization`、`set-state-in-effect`）、`tiered-pricing-editor.tsx:630`（`curly`，本地既有）、`model-mutate-drawer.tsx:129`（`incompatible-library`，上游既有）。

#### 发布与工作流

- 版本：`v1.1.222`（在合并记录提交之后通过 `chore(release): bump version to v1.1.222` 更新 `VERSION`）
- 标签：`v1.1.222`（轻量 tag，打在版本提交上）
- 推送：`main_sunnchao` 分支与 `v1.1.222` tag（`fcc755b15`）推送至 `origin`
- 工作流监测（tag 触发）：
  - `Release (Linux, macOS, Windows)` — run `52090900364`（https://github.com/sunnchao/new-api/actions/runs/52090900364）：部分成功（整体 `failure`）。`Linux Release`（job `161069211377`，4m13s）与 `Windows Release`（job `161069211205`，7m46s）均一次性成功并已发布至 `v1.1.222` Release（https://github.com/sunnchao/new-api/releases/tag/v1.1.222，含 `new-api-v1.1.222`、`new-api-arm64-v1.1.222`、`new-api-v1.1.222.exe`、`checksums-linux.txt`、`checksums-windows.txt` 与 `THIRD-PARTY-LICENSES.md`）；`macOS Release`（job `161069211548`）因 GitHub 托管 macOS arm64 runner 容量不足未分配到机器（`steps: 0`，于 `2026-12-27T10:07:57Z` 满 15 分钟后 `cancelled`，报错 `The job was not acquired by Runner of type hosted even after multiple attempts`，附注 `Due to capacity constraints, jobs targeting macOS arm64 runners may experience longer queue times.`），待 GitHub runner 容量恢复后可执行 `gh run rerun 52090900364 -R sunnchao/new-api --failed` 补齐 macOS 产物。
  - `Publish Docker image (Multi-arch)` — run `52090900400`（https://github.com/sunnchao/new-api/actions/runs/52090900400）：一次性全部成功（arm64 4m26s、amd64 5m42s 镜像构建推送与 Docker Hub 多架构 manifest 19s 均成功）。
  - `Build Electron App` — run `52090900425`（https://github.com/sunnchao/new-api/actions/runs/52090900425）：一次性全部成功（Windows 构建 5m44s 与 release 6s 均成功）。

### 2026-12-27 — 合并 upstream/main 到 main_sunnchao（版本 v1.1.223）

#### 基本轨迹

- 合并提交：`c2cc80362` — `Merge upstream/main into main_sunnchao`
- 合并前本地 HEAD：`fee0abc20`（`docs: record v1.1.222 workflow results in merge SOP`）
- 上游 HEAD：`3a4325fe5`（`fix(relaykit): preserve tool cache boundaries and report dropped instruction media (#8831)`）
- merge-base：`dd24eaedb`
- 上一次上游同步：`ba69058c7`（将 `dd24eaedb` 合入本地 `bcf8e1787`）
- 合并前本地独有提交（自上次同步以来）：
  - `9533dfe6e` `docs: record v1.1.222 upstream merge in merge SOP`
  - `fcc755b15` `chore(release): bump version to v1.1.222`
  - `fee0abc20` `docs: record v1.1.222 workflow results in merge SOP`
- 上游新增提交：1 个，涉及 3 个文件，`+239 / -60`
- 合并提交相对本地第一父提交：3 个文件，`+239 / -60`

#### 上游提交清单（`dd24eaedb..3a4325fe5`）

- `3a4325fe5` fix(relaykit): preserve tool cache boundaries and report dropped instruction media (#8831)

#### 冲突文件与解决方案

- 本次合并无冲突文件（0 个冲突），上游变更仅涉及 `relaykit/relayconvert/` 下 3 个文件，与本地定制无重叠。

#### 合并复核说明

- 本次合并无新增或删除本地特性，未涉及计费、数据库迁移、认证、插件或前端变更，所有本地定制均完整保留。
- 复核 `#8831` 变更摘要：
  - `relaykit/relayconvert/internal/oai_chat/to_oai_responses_req.go`：将 Chat system/developer 指令消息扁平化为 Responses `instructions` 时，对被丢弃的非文本内容块上报 `unsupported_content_part`（带 `messages[i].content[j]` 路径）。
  - `relaykit/relayconvert/internal/oai_responses/to_oai_chat_req.go`：引入 `pendingMarkedMedia` 与 `prefixChanged` 追踪，允许带 `prompt_cache_breakpoint` 的工具文本保持在被提升的尾部媒体之前；在媒体被省略/重排导致前缀变化或存在后续工具拆开时返回带索引的 `oaicache.InvalidBreakpoint`；校验带标记工具结果中的媒体（图片需 URL 或 data URL、音频需内联 WAV/MP3、文件不可省略），失败时返回 `types.ConversionLossError`。
  - `relaykit/relayconvert/request_cache_test.go`：补充对应缓存边界与媒体校验单元测试（`+123` 行）。
- 全量变更清单可用 `git diff --name-status fee0abc20 c2cc80362` 追溯。

#### 验证结果

- `gofmt -l` 与 `git diff --cached --check`：通过，无格式或空白错误、无残留冲突标记、无未跟踪临时文件。
- 独立模块（`GOWORK=off go build ./... && GOWORK=off go test ./... -count=1`）：
  - `relaykit`：全部包通过（`relayconvert` `3.148s`、`internal/oai_chat` `3.151s`、`internal/oai_responses` `3.074s`、`dto` `3.101s`、`match` `3.091s`、`types` `0.056s` 等）。
  - `pluginkit`：通过（`3.397s`）。
  - `tokenkit`：通过（`2.865s`）。
- 根模块编译：`go build ./... && go test ./... -run '^$' -count=1`：全部包编译通过（初次执行因尚未生成前端产物 `web/dist/index.html` 触发 `embed` 报错，完成 `web` 构建后复测通过）。
- 定向 Go 测试（均在 SQLite 测试库下运行；本次无 schema/migration 变更，未连接真实 MySQL / PostgreSQL 实例）：
  - `go test ./relay/channel/openai ./relay/channel/claude ./relay/common ./relay/helper -count=1`：全部通过（`openai` `1.039s`、`claude` `0.930s`、`relay/common` `0.645s`、`relay/helper` `3.745s`）。
  - `go test ./service -run 'Test.*Convert|Test.*Responses' -count=1`：通过（`1.036s`）。
  - `go test ./controller -run 'Test.*Relay|Test.*Responses' -skip 'TestRelayKeepAlive' -count=1`：通过（`8.045s`）。
  - `go test . -count=1`：通过（`0.952s`）。
- 国际化与前端校验：
  - 7 个 `web/src/i18n/locales/*.json`（`translation` 下各 7885 个键）与 `common/log_text.zh-CN.json`（879 个键、0 重复键）JSON 解析通过。
  - `cd web && DISABLE_ESLINT_PLUGIN='true' bun run build`：构建通过（`5.18s`）。
  - `cd web && bunx vitest run --project forks src/features/errors/__tests__/general-error.test.tsx`：1 个测试文件、7 个用例通过（`966ms`）。
- 已知基线（未由本次合并引入，本次未改动）：
  - `controller` 的 `TestRelayKeepAlive` 相关用例在无 Redis 测试环境下的既有空指针问题（同 `v1.1.220` 与 `v1.1.222` 基线）。

#### 发布与工作流

- 版本：`v1.1.223`（在合并记录提交之后通过 `chore(release): bump version to v1.1.223` 更新 `VERSION`）
- 标签：`v1.1.223`（轻量 tag，打在版本提交上）
- 推送：`main_sunnchao` 分支与 `v1.1.223` tag（`2b4032739`）推送至 `origin`
- 工作流监测（tag 触发）：
  - `Release (Linux, macOS, Windows)` — run `52100085472`（https://github.com/sunnchao/new-api/actions/runs/52100085472）：部分成功（整体 `failure`）。`Linux Release`（job `161098735222`，5m33s）与 `Windows Release`（job `161098734976`，5m22s）均一次性成功并已发布至 `v1.1.223` Release（https://github.com/sunnchao/new-api/releases/tag/v1.1.223，含 `new-api-v1.1.223`、`new-api-arm64-v1.1.223`、`new-api-v1.1.223.exe`、`checksums-linux.txt`、`checksums-windows.txt` 与 `THIRD-PARTY-LICENSES.md`）；`macOS Release`（job `161098735268`）因 GitHub 托管 macOS arm64 runner 容量不足未分配到机器（`steps: 0`，于 `2026-12-27T11:29:26Z` 满 15m1s 后 `cancelled`，报错 `The job was not acquired by Runner of type hosted even after multiple attempts`，附注 `Due to capacity constraints, jobs targeting macOS arm64 runners may experience longer queue times.`），待 GitHub runner 容量恢复后可执行 `gh run rerun 52100085472 -R sunnchao/new-api --failed` 补齐 macOS 产物。
  - `Publish Docker image (Multi-arch)` — run `52100085640`（https://github.com/sunnchao/new-api/actions/runs/52100085640）：一次性全部成功（arm64 4m40s、amd64 7m24s 镜像构建推送与 Docker Hub 多架构 manifest 16s 均成功）。
  - `Build Electron App` — run `52100085445`（https://github.com/sunnchao/new-api/actions/runs/52100085445）：一次性全部成功（Windows 构建 9m18s 与 release 14s 均成功）。

### 2026-12-27 — 合并 upstream/main 到 main_sunnchao（版本 v1.1.224）

#### 基本轨迹

- 合并提交：`f60dd73ee` — `Merge upstream/main into main_sunnchao`
- 合并前本地 HEAD：`c2884127f`（`docs: record v1.1.223 workflow results in merge SOP`）
- 上游 HEAD：`5fde6b4f9`（`fix(relay): preserve tool calls and cache hints across Chat, Messages and Responses (#8832)`）
- merge-base：`3a4325fe5`
- 上一次上游同步：`c2cc80362`（将 `3a4325fe5` 合入本地 `fee0abc20`）
- 合并前本地独有提交（自上次同步以来）：
  - `9efd0bbba` `docs: record v1.1.223 upstream merge in merge SOP`
  - `2b4032739` `chore(release): bump version to v1.1.223`
  - `c2884127f` `docs: record v1.1.223 workflow results in merge SOP`
- 上游新增提交：1 个，涉及 20 个文件，`+493 / -147`
- 合并提交相对本地第一父提交：20 个文件，`+493 / -147`

#### 上游提交清单（`3a4325fe5..5fde6b4f9`）

- `5fde6b4f9` fix(relay): preserve tool calls and cache hints across Chat, Messages and Responses (#8832)

#### 冲突文件与解决方案

- 本次合并无冲突文件（0 个冲突）；3 个本地与上游同时修改的文件均自动合并且改动区域互不重叠。

#### 合并复核说明

- 本次合并无新增或删除本地特性，未涉及数据库迁移、认证、插件、计费公式或前端变更（已按门禁完整通读 `.agents/rules/billing.md`）。
- 复核 3 个自动合并重叠文件，确认本地定制均完整保留：
  - `relay/common/relay_info.go`：保留本地 `SubscriptionBillingMode` 字段，合入上游 `chatCacheCapabilities()` 及 `ConvOptions()` 中的 `ChatCacheControl` / `ChatCacheTTL12h`。
  - `relaykit/dto/channel_settings.go`：保留本地 `ChannelSettings.PassThroughHeaderEnabled`，合入上游 `ChannelOtherSettings.ChatCacheControl *bool`。
  - `relaykit/relayconvert/request_registry_test.go`：保留本地 `8K` `imageSize` 测试用例，合入上游 `TestResponsesPrewarmCannotBecomeGeneration` 断言增强及 `TestResponsesCacheOptionLoss`、`TestResponsesExistingCacheOptionsStayCompatible`。
- 复核 `#8832` 变更摘要：
  - 缓存控制能力按 Chat 转换范围判定：新增 `ChannelOtherSettings.ChatCacheControl` 覆盖开关、`convmeta.Options.{ChatCacheControl,ChatCacheTTL12h}` 与 `RelayInfo.chatCacheCapabilities()`（识别 `openrouter.ai`、DashScope `qwen*` 与自定义 OpenAI 渠道上的已知 Claude 目标，避免将 `api.openai.com` 或仿冒域名误判为支持）。
  - 统一 `oaicache.ConvertOptions` 处理 Chat / Responses / Claude / Gemini 之间的 `prompt_cache_options` 转换与损耗诊断（拒绝 `prewarm: true`，按目标与策略处理 `12h` TTL 及 `comparison_response_id`），并更新 `request_registry.go` 传递 `convmeta.Meta`。
  - 提取 `sharedopenai.ToolOutputText` 并新增 `isChatToolContent` / `chatMessageBreakpoint`，避免将工具返回的应用层 JSON 数组误当缓存元数据；保留 Claude `image`/`document`/`search_result` 工具结果块。
  - Chat 转 Responses 时，对 `assistant` 文本上的 `prompt_cache_breakpoint` 记录 `cache_breakpoint_unrepresentable` 诊断而非直接报错；Responses `output_text` 不再写入断点字段。
  - `matchClaudeTool` 支持在已完整闭合且为合法 JSON 对象的工具调用后，按新 ID + 非空名称重绑定被复用的工具定义 `index`。
- 全量变更清单可用 `git diff --name-status c2884127f f60dd73ee` 追溯。

#### 验证结果

- `gofmt -l` 与 `git diff --cached --check`：通过（空输出，无格式或空白错误、无残留冲突标记）。
- 独立模块（`GOWORK=off go build ./... && GOWORK=off go test ./... -count=1`）：
  - `relaykit`：全部包通过（`dto` `0.080s`、`match` `0.065s`、`relayconvert` `0.177s`、`convmeta` `0.090s`、`internal/claude_messages` `0.089s`、`internal/gemini_chat` `0.091s`、`internal/oai_chat` `0.134s`、`internal/oai_responses` `0.082s`、`internal/shared/claude` `0.075s`、`internal/toolconv` `0.074s`、`kitutil` `0.069s`、`reasoning` `0.069s`、`types` `0.069s`）。
  - `pluginkit`：通过（`5.610s`）。
  - `tokenkit`：通过（`0.973s`）。
- 国际化与前端校验：
  - 7 个 `web/src/i18n/locales/*.json`（各 7885 个键、0 重复键）与 `common/log_text.zh-CN.json`（879 个键、0 重复键）JSON 解析通过。
  - `cd web && DISABLE_ESLINT_PLUGIN='true' bun run build`：构建通过（`9.49s`）。
  - `cd web && bunx vitest run --project forks src/features/errors/__tests__/general-error.test.tsx`：1 个测试文件、7 个用例通过（`1.76s`）。
- 根模块编译与定向测试（SQLite 测试环境；本次无 schema/migration 变更，未连接真实 MySQL / PostgreSQL 实例）：
  - `go build ./... && go test ./... -run '^$' -count=1`：全部包编译通过。
  - `go test ./relay -run 'TestMessagesChatCacheControlByEndpoint|TestCustomOpenRouterChatCacheLifetime|TestClaudeExplicitBreakpointsByUpstream' -v -count=1`：全部子用例通过（`1.047s`）。
  - `go test ./relay -skip 'TestImageHelperStreamingBillsOnceAfterFinalUsage' -count=1`：通过（`1.132s`）。
  - `go test ./relay/channel/openai ./relay/channel/claude ./relay/common ./relay/helper -count=1`：全部通过（`openai` `1.070s`、`claude` `1.337s`、`relay/common` `0.643s`、`relay/helper` `4.089s`）。
  - `go test ./service -run 'Test.*Convert|Test.*Responses' -count=1`：通过（`0.962s`）。
  - `go test ./controller -run 'Test.*Relay|Test.*Responses' -skip 'TestRelayKeepAlive' -count=1`：通过（`8.470s`）。
  - `go test . -count=1`：通过（`1.004s`）。
- 已知基线（未由本次合并引入，本次未改动）：
  - `relay/image_handler_test.go` 的 `TestImageHelperStreamingBillsOnceAfterFinalUsage`（内存 SQLite 连接池既有问题，同 `v1.1.222` 基线）。
  - `controller` 的 `TestRelayKeepAlive` 相关用例在无 Redis 测试环境下的既有空指针问题（同 `v1.1.220`、`v1.1.222`、`v1.1.223` 基线）。

#### 发布与工作流

- 版本：`v1.1.224`（在合并记录提交之后通过 `chore(release): bump version to v1.1.224` 更新 `VERSION`）
- 标签：`v1.1.224`（轻量 tag，打在版本提交上）
- 推送：`main_sunnchao` 分支与 `v1.1.224` tag（`2d8f0ca30`）推送至 `origin`
- 工作流监测（tag 触发）：
  - `Release (Linux, macOS, Windows)` — run `52115916399`（https://github.com/sunnchao/new-api/actions/runs/52115916399）：部分成功（整体 `failure`）。`Linux Release`（job `161149359983`，3m59s，含 amd64 无 AVX 启动校验、arm64、checksums 与 `THIRD-PARTY-LICENSES.md`）与 `Windows Release`（job `161149360461`，5m57s）均一次性成功并已发布至 `v1.1.224` Release（https://github.com/sunnchao/new-api/releases/tag/v1.1.224，含 `new-api-v1.1.224`、`new-api-arm64-v1.1.224`、`new-api-v1.1.224.exe`、`checksums-linux.txt`、`checksums-windows.txt` 与 `THIRD-PARTY-LICENSES.md`）；`macOS Release`（job `161149360449`）因 GitHub 托管 macOS arm64 runner 容量不足未分配到机器（`steps: 0`，于 `2026-12-27T13:45:50Z` 满 15m1s 后 `cancelled`，报错 `The job was not acquired by Runner of type hosted even after multiple attempts`，附注 `Due to capacity constraints, jobs targeting macOS arm64 runners may experience longer queue times.`），待 GitHub runner 容量恢复后可执行 `gh run rerun 52115916399 -R sunnchao/new-api --failed` 补齐 macOS 产物。
  - `Publish Docker image (Multi-arch)` — run `52115916484`（https://github.com/sunnchao/new-api/actions/runs/52115916484）：一次性全部成功（arm64 6m03s、amd64 6m32s 镜像构建推送与 Docker Hub / GHCR 多架构 manifest 18s 均成功）。
  - `Build Electron App` — run `52115916414`（https://github.com/sunnchao/new-api/actions/runs/52115916414）：整体 `success`（`build (windows-latest)` job `161149360419`，8m18s，已生成 workflow artifact `windows-build`，ID `17978443487`、277290131 bytes；`release` job `161152553096`，9s，因 `softprops/action-gh-release` 的既有 `windows-build/*` 匹配规则未命中文件，产物仅保留在 Actions artifact 中，未附加到 GitHub Release 页面）。

### 2026-12-28 — 合并 upstream/main 到 main_sunnchao（版本 v1.1.225）

#### 基本轨迹

- 合并提交：`06f56b5a0` — `Merge upstream/main into main_sunnchao`
- 合并前本地 HEAD：`31821cc0a`（`docs: record v1.1.224 workflow results in merge SOP`）
- 上游 HEAD：`9fd2b450f`（`perf(requestplugin): reuse moego for inline media scanning (#8842)`）
- merge-base：`5fde6b4f9`
- 上一次上游同步：`f60dd73ee`（将 `5fde6b4f9` 合入本地 `c2884127f`）
- 合并前本地独有提交（自上次同步以来）：
  - `ee93f2e5f` `docs: record v1.1.224 upstream merge in merge SOP`
  - `2d8f0ca30` `chore(release): bump version to v1.1.224`
  - `31821cc0a` `docs: record v1.1.224 workflow results in merge SOP`
- 上游新增提交：7 个（较 2026-12-28 14:01 监控基线 `5fde6b4..2bca76e` 的 4 个提交外又新增 3 个），涉及 96 个文件，`+2866 / -577`
- 合并提交相对本地第一父提交：96 个文件，`+2874 / -589`
- 上游最新 Tag / Release：仍为 `v1.0.0-rc.53`（无新 Tag / Release）

#### 上游提交清单（`5fde6b4f9..9fd2b450f`）

- `dbab440a1` fix(relay): guard explicit prompt caching by upstream endpoint and model (#8835)
- `5c74c2039` fix(models): 在管理列表分别显示默认价格与服务方独立定价 (#8792)
- `e38e883f7` fix(pricing): 避免未配置的普通价格遮盖任务定价 (#8791)
- `2bca76e42` fix(pricing): 按渠道绑定筛选模型广场的同名任务服务方 (#8790)
- `def9153f5` fix(api): support dashboard writes on CDNs that block PATCH and DELETE (#8844)
- `ec2452faf` fix(requestplugin): skip buffering disabled built-in reply checks (#8836)
- `9fd2b450f` perf(requestplugin): reuse moego for inline media scanning (#8842)

#### 冲突文件与解决方案

| 文件 | 解决方案 |
| --- | --- |
| `router/api-router.go` | 两处冲突均同时保留上游 `registerDashboardWrite`（PATCH/DELETE 兼容 POST 别名）与本地订阅管理路由：`subscriptionAdminRoute` 保留 `DELETE /plans/:id`、`POST /user_subscriptions/:id/renew`、`POST /user_subscriptions/:id/activate`、`GET /all`，同时将 `PATCH /plans/:id` 改为 `/plans/:id/status` 别名、将 `DELETE /user_subscriptions/:id` 改为 `/user_subscriptions/:id/delete` 别名。 |
| `web/src/features/pricing/components/model-price-cell.tsx` | 采用上游 `visible` 收集与 `visible.map` 逻辑（将 `secondaryEntries` 中 `unit === 'request' && field === 'constant'` 的附加费纳入渲染，避免与 `u("constant")` 用量字段冲突并支持区间显示与稳定 `key`），移除本地原有的重复 `additionalCharge` 推入块；同时保留本地 `group: options.selectedGroup || 'default'` 与 `formatPrice`/`formatRequestPrice` 参数签名。 |
| `web/src/features/pricing/components/pricing-columns.tsx` | 保留本地 `getModelListPricingContext` 与 `StatusBadge` + `ModelBillingModeBadge` 双徽标展示，引入 `withBasePricing` 并将 `ModelBillingModeBadge` 的 `model` 改为 `withBasePricing(row.original, options.selectedGroup)`，为数组元素补充 `key='quota'` / `key='mode'` 以消除 `react(jsx-key)` 警告。 |

#### 合并复核说明

- 本次合并无新增或删除本地特性，全部 7 个 `web/src/i18n/locales/*.json` 自动合并通过（各新增 `"No available price"`，7886 个键、0 重复键）。
- 重叠文件语义适配与复核：
  - `controller/pricing.go`：保留本地 `pricingOptionKeys`、`getPricingOptions()`、订阅解锁分组及非管理员隐藏 `UserUnselectableGroups` 逻辑；采用上游 `filterPricingByUsableGroups` 与 `usablePricingGroups`，并在 `!item.OrdinaryPricing && len(item.BillingPluginVariants) == 0` 分支补充清空 `item.ImageSpecPrice = nil`，防止无普通报价时泄露按图规格价。
  - `model/pricing.go`：自动合并结果同时保留本地 `ImageSpecPrice`（字段与 `GetImageSpecPriceCopy` 赋值）及上游 `BillingPluginUsageSchemas`、`OrdinaryPricingGroups`、`PriceUnavailable`、`PricingPluginVariant.EnableGroups`、`sharedGroups`/`ordinaryGroups`/`bindings` 逻辑。
  - `web/src/features/pricing/components/model-card.tsx`：将本地 `additionalChargeEntry` 查询收紧为 `dynamicSummary?.secondaryEntries.find((entry) => entry.unit === 'request' && entry.field === 'constant') ?? null`，展示改为 `{additionalChargeEntry.formattedRange ?? additionalChargeEntry.formatted}`，与上游 `u("constant")` 消歧及区间定价保持一致；保留 `group` 与 `useProviderGroups`、`model={model}`、`No available price`。
  - `web/src/features/pricing/components/cached-price-cell.tsx`、`web/src/features/pricing/lib/dynamic-price.ts`、`web/src/features/pricing/components/pricing-sidebar.tsx`、`web/src/features/pricing/components/model-details.tsx`、`web/src/features/pricing/types.ts`、`web/src/features/subscriptions/api.ts`、`web/src/features/keys/api.ts`、`web/src/features/profile/api.ts`、`middleware/access_token_routes.go`、`middleware/audit.go`、`model/option.go`、`pluginkit/v1.md`、`router/access_token_scope_test.go`：均确认自动合并完整保留双方逻辑（`patchPlanStatus` 已无残留引用，统一改为 `updatePlanStatus`；`pluginkit/v1.md` 保留本地 `sunburst` 计费策略段并合入上游内置回复检查跳过说明）。
- 安全合规复核（OWASP）：`#8844` 新增的控制台 `POST` 别名严格复用原有鉴权/CSRF/审计链，对应 OWASP ASVS v4.0.3 V4.1/V4.2（访问控制与范围校验）、V3.5/V4.2.2（跨站 form-POST 拒绝）、V2.2/V3.7（敏感操作 `SECURITY_PROOF_REQUIRED` 再认证与 `AUTH_SESSION_REQUIRED` 会话校验）及无敏感值审计记录；已由 `TestDashboardPOSTAliases` 与 `TestDashboardPOSTAuthorizationAndAudit` 回归验证通过。
- 数据库兼容说明（`AGENTS.md`）：`model/ability.go` 新增 `CASE WHEN channels.type IN (?, ?) THEN channels.setting END as task_setting` 查询已在本地 SQLite `3.54.0` 测试库验证通过；当前宿主机无 `mysql` / `psql` 客户端且 OrbStack Docker 守护进程未运行，未能连接真实 MySQL / PostgreSQL 实例执行联调，需在后续具备双库环境时补测。
- 全量变更清单可用 `git diff --name-status 31821cc0a 06f56b5a0` 追溯。

#### 验证结果

- 冲突标记与格式：`git diff --check` 通过（`DIFF_CHECK=OK`），无残留冲突标记（`NO_CONFLICT_MARKERS`），`gofmt -w` 后无未格式化 Go 文件。
- 独立模块（`GOWORK=off go build ./... && GOWORK=off go test ./... -count=1`）：
  - `relaykit`：全部包通过（`dto` `2.113s`、`match` `2.122s`、`relayconvert` `2.220s`、`convmeta` `2.076s`、`claude_messages` `2.061s`、`gemini_chat` `2.072s`、`oai_chat` `1.788s`、`oai_responses` `1.628s`、`shared/claude` `1.632s`、`toolconv` `1.222s`、`kitutil` `0.331s`、`reasoning` `0.323s`、`types` `0.315s`）。
  - `pluginkit`：通过（`2.439s`）。
  - `tokenkit`：通过（`0.668s`）。
- 国际化与前端校验：
  - 7 个 `web/src/i18n/locales/*.json`（各 7886 个键、0 重复键，均含 `"No available price"`）与 `common/log_text.zh-CN.json`（879 个键、0 重复键）JSON 解析通过。
  - `cd web && bunx oxfmt -c .oxfmtrc.json --write/--check`（3 个手动合并文件 `model-price-cell.tsx`、`pricing-columns.tsx`、`model-card.tsx`）：通过（`OXFMT_OK`）。
  - `cd web && bunx oxlint`（13 个变更前端文件）：0 errors、9 warnings（均为 `pricing-columns.tsx` 既有未使用导入/变量；原 `react(jsx-key)` 警告已消除）。
  - `cd web && bunx vitest run <23 affected test files>`：18 个测试文件通过、5 个测试文件失败（382 passed / 22 failed / 6 unhandled errors，详见下方已知基线；`task-price-display.test.tsx` 34/34、`model-listing.test.tsx` 29/29、`pricing-controls.test.tsx` 21/21、`sorting.test.ts` 16/16、`detail-preview.test.tsx` 34/34、`delete-requests.test.ts` 1/1、`plugin-pricing.test.tsx` 19/19、`routing.test.tsx` 36/36、`settings.test.tsx` 16/16、`account-security.test.tsx` 17/17、`performance.test.tsx` 1/1、`log-settings.test.tsx` 6/6、`plugins-table.test.tsx` 18/18 均全部通过）。
  - `cd web && bun check -b`：103 errors / 41 files（基线既有，低于 `v1.1.217` 的 108 errors）；手动合并的 `model-price-cell.tsx`、`model-card.tsx`、`cached-price-cell.tsx`、`dynamic-price.ts`、`subscriptions/api.ts` 均为 0 TS 错误（`pricing-columns.tsx` 7 条与 `pricing-table.tsx` 1 条为既有 `HEAD` 问题）。
  - `cd web && DISABLE_ESLINT_PLUGIN='true' bun run build`：构建通过（`14.4s`）。
- 根模块编译与定向 Go 测试（SQLite `3.54.0` 测试环境）：
  - `go build ./... && go test ./... -run '^$' -count=1`：全部包编译通过。
  - `go test ./common ./middleware ./router ./plugins ./relay/requestplugin ./setting/request_plugin_setting -count=1`：全部通过（`common` `2.107s`、`middleware` `2.530s`、`router` `10.419s`、`plugins` `1.553s`、`relay/requestplugin` `2.386s`）。
  - `go test ./model -run 'Test.*Pricing|Test.*Option|Test.*Ability' -count=1`：通过（`0.927s`）。
  - `go test ./controller -run 'Test.*Model|Test.*Pricing|Test.*Setup' -count=1`：通过（`3.379s`）。
  - `go test ./relay -skip 'TestImageHelperStreamingBillsOnceAfterFinalUsage' -count=1`：通过（`1.026s`）。
  - `go test . -count=1`：通过（`0.821s`）。
- 已知基线（均未由本次合并引入，本次未改动）：
  - `web/src/lib/utils.js`（与 `utils.ts` 并存的旧文件，未导出 `getPageNumbers`）导致 Vitest 下 `DataTablePagination` 报 `getPageNumbers is not a function`，影响 `system-tasks-panel.test.tsx`（6 例）、`access-tokens-card.test.tsx`（2 例）、`model-cards.test.tsx` 中 2 个 table 用例以及单独复测的 `pricing-sync.test.tsx`（15 failed / 12 passed）。
  - `model-cards.test.tsx:810`（`switches the card grid to three columns at the xl breakpoint instead of 2xl`）：`closest('.grid')` 命中 `CardHeader` 自身 `.grid` 类。
  - `save-errors.test.tsx`（2 例）：本地 `model-pricing-sheet.tsx` 请求 `GET /api/group/`，未在上游测试 mock 路由中声明。
  - `editor-currency.test.tsx`（9 例）：本地既有 `PricingCurrency` 与 `Record<string, number>` 类型不匹配（见 `model-pricing-panel.tsx:149`、`pricing-conversion-dialog.tsx:71`）。

#### 发布与工作流

- 版本：`v1.1.225`（在合并记录提交之后通过 `chore(release): bump version to v1.1.225` 更新 `VERSION`）
- 标签：`v1.1.225`（轻量 tag，打在版本提交上）
- 推送：`main_sunnchao` 分支与 `v1.1.225` tag（`61a251bd2`）推送至 `origin`
- 工作流监测（tag 触发）：
  - `Release (Linux, macOS, Windows)` — run `52245279894`（https://github.com/sunnchao/new-api/actions/runs/52245279894）：部分成功（整体 `failure`）。`Linux Release`（job `161563798034`，4m14s，含 amd64 无 AVX 启动校验、arm64、checksums 与 `THIRD-PARTY-LICENSES.md`）与 `Windows Release`（job `161563797543`，6m24s）均一次性成功并已发布至 `v1.1.225` Release（https://github.com/sunnchao/new-api/releases/tag/v1.1.225，含 `new-api-v1.1.225`、`new-api-arm64-v1.1.225`、`new-api-v1.1.225.exe`、`checksums-linux.txt`、`checksums-windows.txt` 与 `THIRD-PARTY-LICENSES.md`）；`macOS Release`（job `161563797846`）因 GitHub 托管 macOS arm64 runner 容量不足未分配到机器（`steps: 0`，于 `2026-12-28T07:23:48Z` 满 15m0s 后 `cancelled`，报错 `The job was not acquired by Runner of type hosted even after multiple attempts`，附注 `Due to capacity constraints, jobs targeting macOS arm64 runners may experience longer queue times.`），待 GitHub runner 容量恢复后可执行 `gh run rerun 52245279894 -R sunnchao/new-api --failed` 补齐 macOS 产物。
  - `Publish Docker image (Multi-arch)` — run `52245279905`（https://github.com/sunnchao/new-api/actions/runs/52245279905）：一次性全部成功（arm64 job `161563798053` 5m42s、amd64 job `161563797730` 6m56s 镜像构建推送与 Docker Hub / GHCR 多架构 manifest job `161566974391` 15s 均成功）。
  - `Build Electron App` — run `52245279877`（https://github.com/sunnchao/new-api/actions/runs/52245279877）：整体 `success`（`build (windows-latest)` job `161563797930`，7m47s，已生成 workflow artifact `windows-build`，ID `18029484053`、277322762 bytes；`release` job `161567326002`，16s；产物目前仅保留在 Actions artifact 中，未出现在 GitHub Release 的 6 个附件列表中）。

### 2026-12-28 — 合并 upstream/main 到 main_sunnchao（版本 v1.1.226）

#### 基本轨迹

- 合并提交：`0e9a25d5b` — `Merge upstream/main into main_sunnchao`
- 合并前本地 HEAD：`70b85dcd1`（`docs: record v1.1.225 workflow results in merge SOP`）
- 上游 HEAD：`2f5262d56`（`fix(channel): paginate channel search by tag in tag mode (#8851)`）
- merge-base：`9fd2b450f`
- 上一次上游同步：`06f56b5a0`（将 `9fd2b450f` 合入本地 `31821cc0a`）
- 合并前本地独有提交（自上次同步以来）：
  - `7eadc5804` `docs: record v1.1.225 upstream merge in merge SOP`
  - `61a251bd2` `chore(release): bump version to v1.1.225`
  - `70b85dcd1` `docs: record v1.1.225 workflow results in merge SOP`
- 上游新增提交：1 个，涉及 3 个文件，`+134 / -248`
- 合并提交相对本地第一父提交：3 个文件，`+134 / -248`
- 上游最新 Tag / Release：仍为 `v1.0.0-rc.53`（发布于 `2026-12-17T16:10:30Z`，无新 Tag / Release）

#### 上游提交清单（`9fd2b450f..2f5262d56`）

- `2f5262d56` fix(channel): paginate channel search by tag in tag mode (#8851)

#### 冲突文件与解决方案

- 本次合并无冲突文件（0 个冲突）；`model/channel.go` 自动合并通过，上游改动（第 470 与 1122 行附近）与本地新增函数（第 327–349 行）互不重叠。

#### 合并复核说明

- 本次合并无新增或删除本地特性，未涉及前端、i18n、计费、认证、插件或数据库 schema/migration 变更。
- 复核 `model/channel.go` 确认本地定制 `Channel.ContainsGroup` 与 `ApplyGroupFilter` 完整保留；全仓确认无残留调用已移除的 `model.SearchChannels`、`model.SearchTags` 或 `buildChannelListQuery`。
- 复核 `#8851` 变更摘要：
  - `model/channel.go`：移除 `SearchChannels`、`SearchTags`，新增 `ApplyChannelSearchFilter(query, keyword, model, tagMode)`（在 tag 模式下通过 `tag IN (subquery)` 选出匹配渠道所属的全部非空 tag）。
  - `controller/channel.go`：统一 `GetAllChannels` 与 `SearchChannels` 到共享的 `listChannels`，使用一致的筛选后 `type_counts`、tag 总数与分页排序，在计算 offset 前校验页码边界（`int64(pageInfo.Page-1) <= (total-1)/int64(pageInfo.PageSize)`）避免超大页码整数溢出，并一次性拉取当前页所选 tag 的全部渠道。
  - `controller/channel_test_internal_test.go`：新增 `TestChannelTagPagination`（覆盖 SQLite/MySQL/PostgreSQL、分组/状态/类型筛选、tag 内排序、越界页码、超大 offset 与普通搜索）。
- 数据库兼容说明（`AGENTS.md`）：`model/channel.go` 与 `controller/channel.go` 修改了 SQL 查询逻辑，已在本地嵌入式 SQLite `3.50.4`（`github.com/glebarez/sqlite v1.11.0` / `modernc.org/sqlite v1.40.1`；宿主机 CLI `sqlite3` 为 `3.54.0`）下通过全部 8 个 `TestChannelTagPagination/sqlite` 子用例。当前宿主机未安装 `mysql` / `psql` 客户端且 OrbStack Docker 守护进程未运行（`docker.sock` 不存在），未能连接真实 MySQL / PostgreSQL 实例运行对应子测试，真实双库验证待后续具备环境时补测。
- 全量变更清单可用 `git diff --name-status 70b85dcd1 0e9a25d5b` 追溯。

#### 验证结果

- 格式与空白：`gofmt -l`（所有变更 `.go` 文件）与 `git diff --cached --check` 均通过（空输出，无格式/空白错误、无冲突标记）。
- 根模块编译：`go build ./... && go test ./... -run '^$' -count=1` 全部包编译通过。
- 定向 Go 测试（SQLite `3.50.4` 测试环境）：
  - `go test ./controller -run 'TestChannelTagPagination' -v -count=1`：`PASS`（`0.982s`）；`sqlite` 8/8 子用例全部通过（`list`、`first_tag`、`second_tag`、`past_last_tag`、`overflowing_offset`、`no_matches`、`sort_within_tags`、`individual_channels`）；`mysql` 与 `postgres` 因未设置 `TEST_MYSQL_DSN` / `TEST_POSTGRES_DSN` 按预期 `SKIP`。
  - `go test ./controller -run 'Test.*Channel' -count=1`：`PASS`（`2.675s`）。
  - `go test ./model -run 'Test.*Channel' -count=1`：`PASS`（`0.765s`）。
  - `go test ./router -count=1`：`PASS`（`10.029s`）。
  - `go test . -count=1`：`PASS`（`0.818s`）。
- 工作区检查：无未跟踪测试残留文件。

#### 发布与工作流

- 版本：`v1.1.226`（在合并记录提交之后通过 `chore(release): bump version to v1.1.226` 更新 `VERSION`）
- 标签：`v1.1.226`（轻量 tag，打在版本提交上）
- 推送：`main_sunnchao` 分支与 `v1.1.226` tag（`f9be600e5`）推送至 `origin`
- 工作流监测（tag 触发）：
  - `Release (Linux, macOS, Windows)` — run `52272740165`（https://github.com/sunnchao/new-api/actions/runs/52272740165）：部分成功（整体 `failure`）。`Linux Release`（job `161653486364`，5m18s，含 amd64 无 AVX 启动校验、arm64、checksums 与 `THIRD-PARTY-LICENSES.md`）与 `Windows Release`（job `161653486284`，4m39s）均一次性成功并已发布至 `v1.1.226` Release（https://github.com/sunnchao/new-api/releases/tag/v1.1.226，含 `new-api-v1.1.226`、`new-api-arm64-v1.1.226`、`new-api-v1.1.226.exe`、`checksums-linux.txt`、`checksums-windows.txt` 与 `THIRD-PARTY-LICENSES.md`）；`macOS Release`（job `161653485925`）因 GitHub 托管 macOS arm64 runner 容量不足未分配到机器（`steps: 0`，于 `2026-12-28T10:23:39Z` 满 15m0s 后 `cancelled`，报错 `The job was not acquired by Runner of type hosted even after multiple attempts`，附注 `Due to capacity constraints, jobs targeting macOS arm64 runners may experience longer queue times.`），待 GitHub runner 容量恢复后可执行 `gh run rerun 52272740165 -R sunnchao/new-api --failed` 补齐 macOS 产物。
  - `Publish Docker image (Multi Registries, native amd64+arm64)` — run `52272740028`（https://github.com/sunnchao/new-api/actions/runs/52272740028）：一次性全部成功（arm64 job `161653486551` 5m12s、amd64 job `161653486037` 11m48s 镜像构建推送与 Docker Hub 多架构 manifest job `161659938791` 0m18s 均成功）。
  - `Build Electron App` — run `52272740034`（https://github.com/sunnchao/new-api/actions/runs/52272740034）：整体 `success`（`build (windows-latest)` job `161653485350`，7m33s，已生成 workflow artifact `windows-build`，ID `18042040313`、277253387 bytes；`release` job `161657639878`，0m13s；产物目前仅保留在 Actions artifact 中，未出现在 GitHub Release 的 6 个附件列表中）。

### 2026-12-28 — 合并 upstream/main 到 main_sunnchao（版本 v1.1.227）

#### 基本轨迹

- 合并提交：`daf8bd8de` — `Merge upstream/main into main_sunnchao`
- 合并前本地 HEAD：`e44faa579`（`docs: record v1.1.226 workflow results in merge SOP`）
- 上游 HEAD：`211c37e8e`（`feat(doubao): support Seedance 2.6, 2.6 Flash and large Seedream 5.5 images (#8674)`）
- merge-base：`2f5262d56`
- 上一次上游同步：`0e9a25d5b`（将 `2f5262d56` 合入本地 `70b85dcd1`）
- 合并前本地独有提交（自上次同步以来）：
  - `0438266f1` `docs: record v1.1.226 upstream merge in merge SOP`
  - `f9be600e5` `chore(release): bump version to v1.1.226`
  - `e44faa579` `docs: record v1.1.226 workflow results in merge SOP`
- 上游新增提交：2 个（较巡检基线 `51e3b48e0` 外新增 `#8674`），涉及 2 个文件，`+201 / -53`
- 合并提交相对本地第一父提交：2 个文件，`+201 / -53`
- 上游最新 Tag / Release：仍为 `v1.0.0-rc.53`（发布于 `2026-12-17T16:10:30Z`，无新 Tag / Release）

#### 上游提交清单（`2f5262d56..211c37e8e`）

- `51e3b48e0` feat(doubao): support Seedance 2.5 Flash (#8351)
- `211c37e8e` feat(doubao): support Seedance 2.6, 2.6 Flash and large Seedream 5.5 images (#8674)

#### 冲突文件与解决方案

- 本次合并无冲突文件（0 个冲突），改动仅涉及 `plugins/tasks/doubao/plugin.js` 与 `plugins/doubao_responses_test.go`，与本地定制无重叠。

#### 合并复核说明

- 本次合并无新增或删除本地特性，未涉及前端、i18n、认证或数据库 schema/SQL 变更。
- 已按强制门禁通读 `.agents/rules/billing.md` 与 `pluginkit/v1.md`，核对插件元数据描述规范与计费安全不变量：
  - 豆包插件 `meta.version` 由 `1.5.1` 升至 `1.6.0`；新增 `images_above_2k` 字段描述（`Image generation surcharge unit price (above 2K)` / `图片生成补差单价（2K 以上）`）及 `unitLabel` 符合 `pluginkit/v1.md` 命名规范。
  - `#8351` 与 `#8674` 新增 `doubao-seedance-2-5-flash-261115`（`480p`/`720p`）、`doubao-seedance-2-6-261215`（`720p`/`1080p`/`4k`）与 `doubao-seedance-2-6-flash-261215`（`480p`/`720p`/`1080p`），通过 `videoDuration` 校验时长为 `-1` 或 `[4, 30]` 整数且 `-1` 时预扣最大时长 `30s`（忽略 `metadata.frames`）；通过 `sizePixels` 按像素面积归一分辨率，并以 `declaredVideoModel(ctx)` 统一能力配置与 `videoInputRatio`（避免 Ark Endpoint ID 错配参考视频系数）。
  - Seedream 5.5 `maxPixels` 提升至 `8294400`，新增 `surchargeAbovePixels: 4630000` 与 `images_above_2k`（`images_above_1_5k` 的子集，旧表达式仍按基础价计一次，新表达式仅累加超 2K 补差），单次按量调用仍计 1 张，完成后按实际返回 `data[].size` 结算。
- 全量变更清单可用 `git diff --name-status e44faa579 daf8bd8de` 追溯。

#### 验证结果

- 格式与空白：`gofmt -l plugins/doubao_responses_test.go` 与 `git diff --cached --check` 均通过（空输出，无格式/空白错误、无冲突标记）。
- 根模块编译：`go build ./... && go test ./... -run '^$' -count=1` 全部包编译通过（复用已有 `web/dist/index.html`）。
- 定向与插件 Go 测试（SQLite/内存测试环境；本次无数据库 schema/SQL 变更，所有已运行测试均无 `SKIP`）：
  - `go test ./plugins -run 'TestDoubao' -v -count=1`：`PASS`（`0.860s`）。
  - `go test ./plugins -count=1`：`PASS`（`1.343s`）。
  - `go test ./pkg/jsplugin -count=1`：`PASS`（`0.519s`）。
  - `cd pluginkit && GOWORK=off go build ./... && GOWORK=off go test ./... -count=1`：`PASS`（`2.861s`）。
  - `go test ./controller -run 'Test.*TaskPlugin|Test.*Native' -count=1`：`PASS`（`1.661s`）。
  - `go test . -count=1`：`PASS`（`0.845s`）。
- 工作区检查：无未跟踪测试残留文件。

#### 发布与工作流

- 版本：`v1.1.227`（在合并记录提交之后通过 `chore(release): bump version to v1.1.227` 更新 `VERSION`）
- 标签：`v1.1.227`（轻量 tag，打在版本提交上）
- 推送：`main_sunnchao` 分支与 `v1.1.227` tag（`24c403e5b`）推送至 `origin`
- 工作流监测（tag 触发）：
  - `Release (Linux, macOS, Windows)` — run `52302318233`（https://github.com/sunnchao/new-api/actions/runs/52302318233）：部分成功（整体 `failure`）。`Linux Release`（job `161751985531`，4m30s，含 amd64 无 AVX 启动校验、arm64、checksums 与 `THIRD-PARTY-LICENSES.md`）与 `Windows Release`（job `161751985846`，7m08s）均一次性成功并已发布至 `v1.1.227` Release（https://github.com/sunnchao/new-api/releases/tag/v1.1.227，含 `new-api-v1.1.227`、`new-api-arm64-v1.1.227`、`new-api-v1.1.227.exe`、`checksums-linux.txt`、`checksums-windows.txt` 与 `THIRD-PARTY-LICENSES.md`）；`macOS Release`（job `161751986027`）因 GitHub 托管 macOS arm64 runner 容量不足未分配到机器（`steps: 0`，于 `2026-12-28T13:28:01Z` 满 15m01s 后 `cancelled`，报错 `The job was not acquired by Runner of type hosted even after multiple attempts`，附注 `Due to capacity constraints, jobs targeting macOS arm64 runners may experience longer queue times.`），待 GitHub runner 容量恢复后可执行 `gh run rerun 52302318233 -R sunnchao/new-api --failed` 补齐 macOS 产物。
  - `Publish Docker image (Multi-arch)` — run `52302318299`（https://github.com/sunnchao/new-api/actions/runs/52302318299）：一次性全部成功（arm64 job `161751985683` 5m40s、amd64 job `161751986114` 5m29s 镜像构建推送与 Docker Hub 多架构 manifest job `161755250623` 0m18s 均成功）。
  - `Build Electron App` — run `52302318124`（https://github.com/sunnchao/new-api/actions/runs/52302318124）：整体 `success`（`build (windows-latest)` job `161751985047`，8m14s，已生成 workflow artifact `windows-build`，ID `18052902874`、277256402 bytes；`release` job `161756688283`，0m09s；产物目前仅保留在 Actions artifact 中，未出现在 GitHub Release 的 6 个附件列表中）。

### 2026-12-28 — 合并 upstream/main 到 main_sunnchao（版本 v1.1.228）

#### 基本轨迹

- 合并提交：`8cde13f0c` — `Merge upstream/main into main_sunnchao`
- 合并前本地 HEAD：`8fa05ffa7`（`docs: record v1.1.227 workflow results in merge SOP`）
- 上游 HEAD：`06d1b71de`（`fix(monitor): 计算宿主机 CPU 使用率时不把 iowait 算作占用 (#8849)`）
- merge-base：`211c37e8e`
- 上一次上游同步：`daf8bd8de`（将 `211c37e8e` 合入本地 `e44faa579`）
- 合并前本地独有提交（自上次同步以来）：
  - `3abc88f01` `docs: record v1.1.227 upstream merge in merge SOP`
  - `24c403e5b` `chore(release): bump version to v1.1.227`
  - `8fa05ffa7` `docs: record v1.1.227 workflow results in merge SOP`
- 上游新增提交：2 个，涉及 4 个文件，`+85 / -8`
- 合并提交相对本地第一父提交：4 个文件，`+85 / -8`
- 上游最新 Tag / Release：仍为 `v1.0.0-rc.53`（发布于 `2026-12-17T16:10:30Z`，无新 Tag / Release）

#### 上游提交清单（`211c37e8e..06d1b71de`）

- `f8c61286e` fix(doubao): keep layer metadata in openai image responses (#8853)
- `06d1b71de` fix(monitor): 计算宿主机 CPU 使用率时不把 iowait 算作占用 (#8849)

#### 冲突文件与解决方案

- 本次合并无冲突文件（0 个冲突），改动仅涉及 `common/system_monitor.go`、`common/system_monitor_test.go`、`plugins/tasks/doubao/plugin.js` 与 `plugins/doubao_responses_test.go`，与本地定制无重叠。

#### 合并复核说明

- 本次合并无新增或删除本地特性，未涉及前端、i18n、认证或数据库 schema/SQL 变更。
- `#8853`（豆包 OpenAI 图片协议响应）：已通读 `pluginkit/v1.md` 与 `.agents/rules/billing.md`；本次仅在 `plugins/tasks/doubao/plugin.js` 的 `protocols.openai_image.render` 中将 `{ url: trimmed(item.url) }` 改为 `Object.assign({}, item, { url: trimmed(item.url) })`，以保留 Ark 返回的图层元数据（如 `size`、`z_index`、`name`、`bounding_box`），未改动 `meta`、`usageSchema` 或计费结算逻辑；`plugins/doubao_responses_test.go` 同步更新断言覆盖 Ark 字段。
- `#8849`（宿主机 CPU 使用率监控）：`common/system_monitor.go` 新增 `hostCPUUsage` 记录上次 `cpu.Times(false)` 采样基线，替换原 `cpu.Percent(0, false)`，计算区间占用率时排除 `iowait`（等待磁盘的空闲时间），对内核可能小幅回退的 `iowait`/`idle` 差值按 `max(0, ...)` 归零，保留 `steal` 计入占用且不重复累加 `guest`/`guestNice`（首次采样仅建基线）；`common/system_monitor_test.go` 新增 `TestHostCPUUsage` 6 组表驱动用例。
- 全量变更清单可用 `git diff --name-status 8fa05ffa7 8cde13f0c` 追溯。

#### 验证结果

- 格式与空白：`gofmt -l common/system_monitor.go common/system_monitor_test.go plugins/doubao_responses_test.go` 与 `git diff --cached --check` 均通过（空输出，无格式/空白错误、无冲突标记）。
- 根模块编译：`go build ./... && go test ./... -run '^$' -count=1` 全部包编译通过（复用已有 `web/dist/index.html`）。
- 定向与包测试（无数据库 schema/SQL 变更，所有运行测试均退出码 0）：
  - `go test ./common -run 'TestHostCPUUsage|TestContainer|TestSystemOverload' -v -count=1`：`PASS`（`0.442s`，含 `TestHostCPUUsage` 6/6 子用例）。
  - `go test ./common -count=1`：`PASS`（`1.624s`）。
  - `go test ./plugins -run 'TestDoubao' -v -count=1`：`PASS`（`0.862s`，含 `TestDoubaoOpenAIImageProtocol/render_returns_the_delivered_images_with_their_Ark_fields`）。
  - `go test ./plugins -count=1`：`PASS`（`1.358s`）。
  - `go test ./pkg/jsplugin -count=1`：`PASS`（`0.519s`）。
  - `cd pluginkit && GOWORK=off go build ./... && GOWORK=off go test ./... -count=1`：`PASS`（`4.192s`）。
  - `go test . -count=1`：`PASS`（`0.833s`）。
- 工作区检查：无未跟踪测试残留文件。

#### 发布与工作流

- 版本：`v1.1.228`（在合并记录提交之后通过 `chore(release): bump version to v1.1.228` 更新 `VERSION`）
- 标签：`v1.1.228`（轻量 tag，打在版本提交上）
- 推送：`main_sunnchao` 分支与 `v1.1.228` tag（`2f1080f4b`）推送至 `origin`
- 工作流监测（tag 触发）：
  - `Release (Linux, macOS, Windows)` — run `52314463826`（https://github.com/sunnchao/new-api/actions/runs/52314463826）：部分成功（整体 `failure`）。`Linux Release`（job `161793024004`，4m15s，含 amd64 无 AVX 启动校验、arm64、checksums 与 `THIRD-PARTY-LICENSES.md`）与 `Windows Release`（job `161793023917`，6m42s）均一次性成功并已发布至 `v1.1.228` Release（https://github.com/sunnchao/new-api/releases/tag/v1.1.228，含 `new-api-v1.1.228`、`new-api-arm64-v1.1.228`、`new-api-v1.1.228.exe`、`checksums-linux.txt`、`checksums-windows.txt` 与 `THIRD-PARTY-LICENSES.md`）；`macOS Release`（job `161793023450`）因 GitHub 托管 macOS arm64 runner 容量不足未分配到机器（`steps: 0`，于 `2026-12-28T14:38:26Z` 满 15m01s 后 `cancelled`，报错 `The job was not acquired by Runner of type hosted even after multiple attempts`，附注 `Due to capacity constraints, jobs targeting macOS arm64 runners may experience longer queue times.`），待 GitHub runner 容量恢复后可执行 `gh run rerun 52314463826 -R sunnchao/new-api --failed` 补齐 macOS 产物。
  - `Publish Docker image (Multi-arch)` — run `52314463799`（https://github.com/sunnchao/new-api/actions/runs/52314463799）：一次性全部成功（arm64 job `161793023455` 6m14s、amd64 job `161793023730` 7m07s 镜像构建推送与 Docker Hub / GHCR 多架构 manifest job `161797461984` 0m26s 均成功）。
  - `Build Electron App` — run `52314463828`（https://github.com/sunnchao/new-api/actions/runs/52314463828）：整体 `success`（`build (windows-latest)` job `161793024106`，7m02s，已生成 workflow artifact `windows-build`，ID `18056414579`、277253886 bytes；`release` job `161797355225`，0m08s；产物目前仅保留在 Actions artifact 中，未出现在 GitHub Release 的 6 个附件列表中）。

### 2026-12-30 — 合并 Chirou OAuth 与余额迁移到 main_sunnchao（版本 v1.1.229）

#### 基本轨迹

- 合并提交 `07cf26c51e3651131ec35042df464bd78debf22c`，使用 `git merge --no-commit --no-ff sunnchao/chirou-oauth-balance-migration`，冲突 0 个。
- 合并前 `origin/main_sunnchao` 为 `f39f0a2670d0fab772cbe87c8bd96d3d12fe260f`，本地 HEAD 与 merge-base 同为 `69f66a2d0265037c2ad96c73a3c2f52259b11175`。`git fetch upstream` 后 `upstream/main` 为 `06d1b71dee9c73b632ad6082d982b5d2cea1b4ab`，已在基线内。
- 特性 HEAD 为 `9c6d909ab94838501c237e88ee4d61b242376d6a`，合并树与它完全一致。相对第一父提交共 41 个文件（+8275 / -112），相对远端生产基线共 51 个文件（+9379 / -36）。与已验证的 `origin/test`（`441b9e12d`）仅差测试专用 `.github/workflows/docker-test-image.yml`。

#### 生产基线后的特性提交

- `69f66a2d0` feat(auth): add Sub2API one-click SSO（合并前的本地提交，随本次发布推送）
- `251157cf6` feat(auth): add Sub2API OAuth app management, one-click pairing, and atomic balance migration
- `9c6d909ab` fix(auth): sync Sub2API OAuth cache immediately via Redis and recheck idempotency under row lock

#### 合并复核

- `common/sub2api_sso.go`、`controller/sub2api_*`、`router/` 与 `middleware/` 覆盖 SSO、授权同意、应用配对、权限与审计。`pkg/jsplugin/host.go` 与 `pluginkit/host.go` 预留 `/sso` 路由。旧单客户端登录配置可继续使用。
- `model/main.go` 注册应用、授权、迁移账本三张表。`model/sub2api_balance.go` 在事务内锁定用户并复查幂等键，按确认金额扣款和写账。`main.go` 接入 OAuth 配置同步。前端授权页、个人安全与应用管理沿用 `ConfirmDialog`、`Dialog`、`CopyButton` 等共享组件。
- 本轮参考 OWASP [ASVS 5.0.0](https://github.com/OWASP/ASVS/releases/tag/v5.0.0_release) V3.5.1、V7.6.2、V10.4.1–3、V10.4.6、V16.2.5 及 [Authentication](https://cheatsheetseries.owasp.org/cheatsheets/Authentication_Cheat_Sheet.html)、[Session Management](https://cheatsheetseries.owasp.org/cheatsheets/Session_Management_Cheat_Sheet.html)、[OAuth2](https://cheatsheetseries.owasp.org/cheatsheets/OAuth2_Cheat_Sheet.html)、[CSRF](https://cheatsheetseries.owasp.org/cheatsheets/Cross-Site_Request_Forgery_Prevention_Cheat_Sheet.html)、[MFA](https://cheatsheetseries.owasp.org/cheatsheets/Multifactor_Authentication_Cheat_Sheet.html)。已测回调地址、PKCE、会话与 CSRF 绑定、MFA、过期、取消、重复兑换拒绝和日志脱敏。V10.4.2 中重放后撤销此前已发令牌的行为未独立验证。

#### 验证结果

- Go `1.26.12`。`gofmt -l` 检查全部 23 个变更 Go 文件、`git diff --cached --check origin/main_sunnchao`、`git diff --check` 通过。`go build ./...`、`go test ./... -run '^$' -count=1` 通过。
- `go test ./controller -run '^TestSub2API' -v -count=1` 11/11 通过，含配对并发、过期、限流、授权隔离、撤销、超时重试、并发全额扣款和账本一致性。`go test ./controller ./model ./service -run 'Test.*(Sub2API|OAuth|SSO|AuthFlow|AuthSession|UserSession|SecurityProof|AccessToken)' -count=1` 和 `go test . ./common ./middleware ./router ./pkg/jsplugin -count=1` 通过。
- `pluginkit/` 下 `GOWORK=off go build ./...` 通过。`GOWORK=off go test ./... -count=1` 首轮并行校验时 `TestEngineMemoryLimitIsPerHookCall`、`TestCallTransformResults` 超时，单独复跑整模块通过（2.939s）。
- 三库实测使用 SQLite `3.50.4`、MySQL `8.4.13`、PostgreSQL `18.7`，每种引擎配置独立日志库。临时验证程序通过 `git archive v1.1.228` 取得上版源码，在上版目录执行 `go build -o $D/v228 $D/boot.go $D/seed.go`，在合并目录执行 `go build -o $D/candidate $D/boot.go $D/current.go`（`$D` 为临时目录）。`python3 $D/matrix.py sqlite`、`python3 $D/matrix.py mysql`、`python3 $D/matrix.py pg` 共 15 阶段通过。每库均执行候选版本新建与重启，上版写入用户、授权流程和日志后升级再重启，均走 `model.InitDB` / `model.InitLogDB`。已检查原数据、索引与唯一约束、一次性配对、并发全额迁移、幂等键冲突、单笔账本与单条迁移日志。
- `web/` 使用 Bun `1.4.3`，`bun install --frozen-lockfile` 通过，`bun.lock` 摘要一致。变更文件 `bunx oxfmt -c .oxfmtrc.json --check`、`bunx oxlint -c .oxlintrc.json` 通过。`bunx vitest run src/features/auth/sub2api src/features/security/__tests__/sub2api-grants-card.test.tsx src/features/system-settings/auth/sub2api-oauth src/i18n` 5 个文件、17 项全过。`DISABLE_ESLINT_PLUGIN=true VITE_REACT_APP_VERSION=v1.1.229 bun run build` 通过，产物 69044.0 kB，gzip 21564.3 kB。
- `bun run i18n:sync` 在基线与合并后语言文件的临时副本执行。七语均缺失 0、多余 0，合并后 7 份 JSON 与同步结果相同。逐项校验模块 16 键与新增 96 个全局键的非空值和占位符通过。同步报告提示日语 5 条、俄语 7 条、简中 3 条同英文，较上版仅多俄语的应用名示例 `Sub2API Production`。
- 已复现的基线问题。`bun check -b` 在 `v1.1.228`、合并前和合并后均返回 41 个文件的相同 103 条诊断。把 Vitest 范围扩至整个 `src/features/security` 时 80/82 通过，`access-tokens-card.test.tsx` 的 2 项 `getPageNumbers is not a function` 在 `v1.1.228` 同样失败。

#### 发布与工作流

- 合并记录提交 `bd3156b4dfcac74ad114205c4aa374884929138c` 后，独立提交 `69f822b297b4263086a30c76a7665d3d280b4ed7` 将 `VERSION` 递增至 `v1.1.229`。已依次推送 `origin/main_sunnchao` 与指向版本提交的轻量标签。正式版于 `2026-12-30T02:50:34Z` 发布，核验时共 8 个附件。[Tag](https://github.com/sunnchao/new-api/tree/v1.1.229) · [Release](https://github.com/sunnchao/new-api/releases/tag/v1.1.229)
- Release 工作流整体为 `failure`。Linux 和 Windows 成功，macOS 未获分配 runner。[Release #52665508948](https://github.com/sunnchao/new-api/actions/runs/52665508948)
  - Linux（job `162983990793`，4m22s，含 amd64 无 AVX 启动校验）与 Windows（job `162983990093`，6m30s）已发布 `new-api-v1.1.229`、`new-api-arm64-v1.1.229`、`new-api-v1.1.229.exe`、`checksums-linux.txt`、`checksums-windows.txt` 与 `THIRD-PARTY-LICENSES.md`。下载的三个二进制文件 SHA-256 均与对应清单一致。
  - macOS（job `162983989747`）从 `02:46:16Z` 排队至 `03:01:17Z`，15m01s 后取消，执行 0 步。GitHub 注明 macOS arm64 托管 runner 容量不足，报错 `The job was not acquired by Runner of type hosted even after multiple attempts`。待容量恢复后执行 `gh run rerun 52665508948 -R sunnchao/new-api --failed` 补齐 `new-api-macos-v1.1.229` 和 `checksums-macos.txt`。[任务记录](https://github.com/sunnchao/new-api/actions/runs/52665508948/job/162983989747)
- Electron 工作流为 `success`。Windows 构建（job `162983989420`，7m12s）生成 `windows-build`（artifact `18206345657`，SHA-256 `e583f98661650932f6a303e71e70266d78a499ab29fcfaa0103a7c649d2c0c64`）。发布步骤（job `162987102844`，12s）报告 `Pattern 'windows-build/*' does not match any files`，两个 EXE 位于压缩包根目录。核验构建提交及压缩包摘要后，使用 `gh release upload` 原样补传，Release 附件大小和 SHA-256 均与原件一致。[Build Electron App #52665508890](https://github.com/sunnchao/new-api/actions/runs/52665508890)
  - 便携版 `New-API-App.1.1.229.exe`（138600393 字节），SHA-256 `fad4ee102244d91f58271bffb409c2deb25d30037c2cf36c0b607b1761ff497e`。
  - 安装版 `New-API-App.Setup.1.1.229.exe`（138843122 字节），SHA-256 `d2f13d828d54e848a24d00e458cf48460e80c7d76eda41310817cc2234fe6d09`。
- Docker 工作流为 `success`。amd64（job `162983989442`，5m07s）、arm64（job `162983989814`，6m19s）与双仓库多架构清单（job `162986747559`，14s）均一次成功。[Publish Docker image #52665508886](https://github.com/sunnchao/new-api/actions/runs/52665508886)
  - 使用 `docker buildx imagetools inspect` 核验 `ghcr.io/sunnchao/new-api` 和 `sunchaowang/new-api` 的 `latest` 与 `v1.1.229`，四个引用的索引摘要均为 `sha256:fb5841ba12d96220a49f1ee94b0153c0bd8f1f4ef149c9a48ee26c8bddc9dec2`。
  - `linux/amd64` 清单为 `sha256:3460ad2763212f04490f768482d6ef0611fceb409723356fac43cbd6806b5958`，`linux/arm64` 清单为 `sha256:2ab0ead7e3ad10ba219da339b4dd62d4594264b3feb8252baa94f7e9c02d4b4b`。四个引用的两种架构均标注 `org.opencontainers.image.revision=69f822b297b4263086a30c76a7665d3d280b4ed7` 与 `org.opencontainers.image.version=v1.1.229`。

### 2026-12-30 — 合并 upstream/main 到 main_sunnchao（版本 v1.1.230）

#### 基本轨迹

- 合并提交：`fb747a2a5` — `Merge upstream/main into main_sunnchao`
- 合并前本地 HEAD：`a44428e69`（`docs: record v1.1.229 workflow results in merge SOP`）
- 上游 HEAD：`2bd23b463`（`fix(relaykit): preserve numbers in buffered Responses to Claude tool arguments (#8743)`）
- merge-base：`06d1b71de`
- 上一次上游同步：`8cde13f0c`（将 `06d1b71de` 合入本地 `8fa05ffa7`）
- 合并前本地独有提交（自上次上游同步以来）：
  - `92d7625b8` `docs: record v1.1.228 upstream merge in merge SOP`
  - `2f1080f4b` `chore(release): bump version to v1.1.228`
  - `f39f0a267` `docs: record v1.1.228 workflow results in merge SOP`
  - `69f66a2d0` `feat(auth): add Sub2API one-click SSO`
  - `251157cf6` `feat(auth): add Sub2API OAuth app management, one-click pairing, and atomic balance migration`
  - `9c6d909ab` `fix(auth): sync Sub2API OAuth cache immediately via Redis and recheck idempotency under row lock`
  - `07cf26c51` `Merge sunnchao/chirou-oauth-balance-migration into main_sunnchao`
  - `bd3156b4d` `docs: record v1.1.229 Chirou OAuth and balance migration merge in merge SOP`
  - `69f822b29` `chore(release): bump version to v1.1.229`
  - `a44428e69` `docs: record v1.1.229 workflow results in merge SOP`
- 上游新增提交：3 个，涉及 8 个文件，`+99 / -2`
- 合并提交相对本地第一父提交：8 个文件，`+99 / -2`
- 上游最新 Tag / Release：仍为 `v1.0.0-rc.53`（发布于 `2026-12-17T16:10:30Z`，无新 Tag / Release）

#### 上游提交清单（`06d1b71de..2bd23b463`）

- `c45110eb2` fix(dto): report openai-video for advanced-custom /v1/videos routes (#8624)
- `721a431f2` fix(relaykit): 避免在工具调用增量中补入空类型 (#8871)
- `2bd23b463` fix(relaykit): preserve numbers in buffered Responses to Claude tool arguments (#8743)

#### 冲突文件与解决方案

- 本次合并无冲突文件（0 个冲突）；`relaykit/dto/channel_settings.go` 与 `relaykit/dto/openai_response.go` 自动合并通过，上游改动位置与本地定制互不重叠。

#### 合并复核说明

- 本次合并无新增或删除本地特性，未涉及前端、i18n、认证、计费、插件或数据库 schema/SQL 变更。
- 复核两个自动合并重叠文件：
  - `relaykit/dto/channel_settings.go`：完整保留本地 `PassThroughHeaderEnabled`（第 21 行），并合入上游 `advancedCustomEndpointPathOpenAIVideos = "/v1/videos"` 与对应 `types.EndpointTypeOpenAIVideo` 分支。
  - `relaykit/dto/openai_response.go`：完整保留本地 `GetOpenAIError` 中的 `err["status"]` 解析（第 768 行），并合入上游 `ToolCallResponse.Type` 的 `json:"type,omitempty"`。
- 上游变更摘要：
  - `#8624`：高级自定义渠道 `/v1/videos` 路由在 `SupportedEndpointTypesForModel` 中正确报告 `openai-video`（附 `TestAdvancedCustomVideoRouteReportsOpenAIVideoEndpoint`）。
  - `#8871`：`ToolCallResponse.Type` 添加 `omitempty`，避免流式工具调用增量补入空 `type` 字段（附 `TestHandleStreamFormatPreservesToolCallDeltas`）。
  - `#8743`：`kitutil` 新增 `UnmarshalUseNumber`（要求单个合法 JSON 文档，兼容无损解码回退标准 `json.Decoder.UseNumber()`），`oai_responses.responsesArgumentsToClaudeInput` 改用该方法保留缓冲 Responses 转 Claude 工具参数中的大整数与高精度小数（附 `TestUnmarshalUseNumberRequiresOneDocument` 与 `TestConvertResponsePreservesClaudeToolInputNumbers`）。
- 全量变更清单可用 `git diff --name-status a44428e69 fb747a2a5` 追溯。

#### 验证结果

- 格式与空白：`gofmt -l`（8 个变更 `.go` 文件）与 `git diff --cached --check` 均通过（空输出，无格式/空白错误、无冲突标记）。
- 独立模块 `relaykit/`：`cd relaykit && GOWORK=off go build ./... && GOWORK=off go test ./... -count=1` 全部通过（`dto` `2.097s`、`match` `2.070s`、`relayconvert` `2.325s`、`convmeta` `2.053s`、`claude_messages` `2.053s`、`gemini_chat` `2.069s`、`oai_chat` `2.122s`、`oai_responses` `1.720s`、`shared/claude` `1.696s`、`toolconv` `1.315s`、`kitutil` `0.568s`、`reasoning` `0.568s`、`types` `0.570s`）。
- 根模块编译：`go build ./... && go test ./... -run '^$' -count=1` 全部包编译通过（复用已有 `web/dist/index.html`）。
- 定向与包测试（均退出码 0）：
  - `go test ./relay/channel/openai -run 'TestHandleStreamFormatPreservesToolCallDeltas|TestOaiStreamHandler' -v -count=1`：`PASS`（`1.003s`，含 `TestHandleStreamFormatPreservesToolCallDeltas/force_format` 与 `thinking_to_content`）。
  - `go test ./relay/channel/openai ./relay/channel/claude ./relay/channel/gemini ./relay/channel/ollama ./common -count=1`：`PASS`（`openai` `0.992s`、`claude` `0.868s`、`gemini` `0.864s`、`ollama` `0.870s`、`common` `1.438s`）。
  - `go test ./service -run 'TestResponseConverterFacades|TestStreamResponseConverterFacades|TestRequestConverterFacade|Test.*Convert' -count=1`：`PASS`（`0.892s`）。
  - `go test . -count=1`：`PASS`（`0.893s`）。
- 工作区检查：无未跟踪测试残留文件。

#### 发布与工作流

- 版本：`v1.1.230`（在合并记录提交之后通过 `chore(release): bump version to v1.1.230` 更新 `VERSION`）
- 标签：`v1.1.230`（轻量 tag，打在版本提交上）
- 推送：`main_sunnchao` 分支与 `v1.1.230` tag（`076611ecb`）推送至 `origin`
- 工作流监测（tag 触发）：
  - `Release (Linux, macOS, Windows)` — run `52723455915`（https://github.com/sunnchao/new-api/actions/runs/52723455915）：部分成功（整体 `failure`）。`Linux Release`（job `163174749385`，3m57s，含 amd64 无 AVX 启动校验、arm64、checksums 与 `THIRD-PARTY-LICENSES.md`）与 `Windows Release`（job `163174749506`，4m42s）均一次性成功并已发布至 `v1.1.230` Release（https://github.com/sunnchao/new-api/releases/tag/v1.1.230，含 `new-api-v1.1.230`、`new-api-arm64-v1.1.230`、`new-api-v1.1.230.exe`、`checksums-linux.txt`、`checksums-windows.txt` 与 `THIRD-PARTY-LICENSES.md`）；`macOS Release`（job `163174749043`）因 GitHub 托管 macOS arm64 runner 容量不足未分配到机器（`steps: 0`，于 `2026-12-30T09:56:50Z` 满 15m01s 后 `cancelled`，报错 `The job was not acquired by Runner of type hosted even after multiple attempts`，附注 `Due to capacity constraints, jobs targeting macOS arm64 runners may experience longer queue times.`），待 GitHub runner 容量恢复后可执行 `gh run rerun 52723455915 -R sunnchao/new-api --failed` 补齐 macOS 产物。
  - `Publish Docker image (Multi-arch)` — run `52723455930`（https://github.com/sunnchao/new-api/actions/runs/52723455930）：一次性全部成功（arm64 job `163174749293` 4m20s、amd64 job `163174748813` 7m11s 镜像构建推送与 Docker Hub / GHCR 多架构 manifest job `163178677032` 0m16s 均成功）。
  - `Build Electron App` — run `52723455999`（https://github.com/sunnchao/new-api/actions/runs/52723455999）：整体 `success`（`build (windows-latest)` job `163174749194`，8m22s，已生成 workflow artifact `windows-build`，ID `18228134722`、277492460 bytes、`sha256:77c2ce1a5543a1d8cde6245e7afabefe7750e0a6d100e546f4fc68ff849412ef`；`release` job `163179283951`，0m07s；产物目前仅保留在 Actions artifact 中，未出现在 GitHub Release 的 6 个附件列表中）。

### 2026-12-30 — 合并 upstream/main 到 main_sunnchao（版本 v1.1.231）

#### 基本轨迹

- 合并提交：`20f5e43a2` — `Merge upstream/main into main_sunnchao`
- 合并前本地 HEAD：`47c022494`（`docs: record v1.1.230 workflow results in merge SOP`）
- 上游 HEAD：`910718fc6`（`fix(web): show applicable prices and distinguish skipped channel tests`）
- merge-base：`2bd23b463`
- 上一次上游同步：`fb747a2a5`（将 `2bd23b463` 合入本地 `a44428e69`）
- 合并前本地独有提交（自上次上游同步以来）：
  - `17e811776` `docs: record v1.1.230 upstream merge in merge SOP`
  - `076611ecb` `chore(release): bump version to v1.1.230`
  - `47c022494` `docs: record v1.1.230 workflow results in merge SOP`
- 上游新增提交：4 个，涉及 50 个文件，`+2797 / -778`
- 合并提交相对本地第一父提交：50 个文件，`+2835 / -816`（含 `gofmt` 对齐 `setting/billing_setting/tiered_billing.go` 与 `oxfmt` 格式化）
- 上游最新 Tag / Release：仍为 `v1.0.0-rc.53`（发布于 `2026-12-17T16:10:30Z`，无新 Tag / Release）

#### 上游提交清单（`2bd23b463..910718fc6`）

- `ee963670b` fix(billing): resolve task prices by serving channel for discovery, quotes and relay
- `a1acc98e9` feat(pricing): edit active rates directly and preserve inherited model prices
- `80c65a883` fix(plugins): resolve pricing and manual probes from model-specific routes
- `910718fc6` fix(web): show applicable prices and distinguish skipped channel tests

#### 冲突文件与解决方案

| 文件 | 解决方案 |
| --- | --- |
| `web/src/features/system-settings/models/model-pricing-sheet.tsx` | 预览侧栏 `<aside>` 保留上游 `{!scoped && ( ... )}` 条件包裹，同时在内部完整保留本地 `CopyButton`（复制表达式）、`max-h-36 overflow-y-auto font-mono text-xs leading-5 break-all whitespace-pre-wrap` 与 `parsedRequestRuleSummary` 请求规则摘要块。 |
| `web/src/features/system-settings/models/task-usage-pricing-editor.tsx` | 采用上游 `editorOptions`（移除多余 `{' '}`）与 `requestRules` 提取、紧凑模式 `Collapsible`（Advanced）与 `Remove saved price`；`ConfirmDialog` 保留本地 `rawConfig`（同步修正冲突块外的两处 `rawMatrix`）；`TaskGroupPricingEditor` 增加 `(!props.compact \|\| Boolean(props.billingExpr))` 门禁以避免未定价紧凑表单暴露零值分组覆写；`RequestSimulation` 保留本地 `generateTaskGroupPricingExpr`。 |

- 其余 14 个重叠文件（含 `task-plugin-pricing-editor.tsx`、全部 7 个 `web/src/i18n/locales/*.json` 及全部 9 个重叠 Go 文件）均自动合并通过（0 个冲突）。

#### 合并复核说明

- 本次合并涉及计费、插件定价路由及前端 i18n/UI，已按强制门禁通读 `.agents/rules/billing.md`、`pkg/billingexpr/expr.md`、`pluginkit/v1.md`、`web/AGENTS.md` 以及 `.agents/skills/{i18n-translate,shadcn-ui,vercel-react-best-practices}/SKILL.md`。
- 本次合并无新增或删除本地特性，复核全部 14 个自动合并重叠文件确认本地定制完整保留：
  - `relay/relay_task.go` / `service/task_billing.go`：保留 `HandleGroupRatio` 前置、`ExpressionGroup: info.UsingGroup`、`BillingGroup: info.UsingGroup`、`taskSubscriptionBillingMode` 与两处 `billing_group` 日志字段，合入上游 `ResolveTaskPrice`、`TaskPriceSource`/`TaskPriceModel`、`price.Issue`、`TaskConsumptionOther` 与 `info.IsChannelTest` 守卫。
  - `model/pricing.go` / `relay/helper/price.go` / `setting/billing_setting/tiered_billing.go`：保留 `ImageSpecPrice`、`GetImageSpecPriceCopy`、`OverlayImageSpecPrice`、`backup_auto_group` 与 `FixedPriceUnit`，合入上游 `pricingScopes`、`pluginEndpointTypes`、`PriceConfig`/`TaskPrice` 与 `CurrentPrice`。
  - `controller/channel-test.go` / `controller/model.go` / `middleware/distributor.go` / `relay/common/relay_info.go`：保留 `input.UsingGroup = info.UsingGroup`、`ContextKeyTokenModelLimitEnabled`、`IsGroupUnlockedBySubscription`、`TokenBackupGroup` 与 `SubscriptionBillingMode`，合入上游任务渠道同步生图测试、`channel_test_unsupported`、`PricedTaskModels`、`ChannelServesTaskPlugin` 与 `TaskPriceSource`/`TaskPriceModel`。
  - `web/src/features/system-settings/models/task-plugin-pricing-editor.tsx`：保留本地 `availableGroups` 属性与向 `TaskUsagePricingEditor` 的透传。
  - `web/src/features/usage-logs/components/dialogs/details-dialog.tsx` / `detail-preview.test.tsx` / `types.ts` / `channel-actions.ts` / `model-pricing-core.ts`：保留本地 `request_ip`、`formatLogCacheHitRate`、`matchedFixedRequestRule`、`billing_group`、`imageSpecPrices` 与 `onSuccess?: (newId?: number) => void`，合入上游 `Price source` / `Usage source`、测试估算提示、`is_channel_test`、`UNSUPPORTED_CHANNEL_TEST` 与 `providerPricesOnly`。
- 上游变更摘要：
  - `ee963670b`：新增 `model/pricing_scope.go`，按实际服务渠道解析发现接口、报价与中继的任务价格（`PricedTaskModels`、`ProviderTaskPriced`、`ChannelServesTaskPlugin`）。
  - `a1acc98e9`：管理端定价编辑直接编辑当前生效费率并保留继承的模型级价格（`providerPricesOnly`、紧凑模式编辑、未定价提示与变体渠道徽标）。
  - `80c65a883`：按模型专属路由解析插件定价与手动渠道测试（`TaskModelBinding`、`ModelRelayRoutes`、仅对同步生图协议放行任务测试）。
  - `910718fc6`：前端展示适用价格与用量/价格来源，并区分跳过的渠道测试（新增 18 条 7 语 i18n 键）。
- 已还原 `bun run i18n:sync` 产生的 4 个已跟踪 `web/src/i18n/locales/_reports/*.untranslated.json` 报告文件变更，确保合并提交仅包含 50 个上游/冲突解决文件。
- 全量变更清单可用 `git diff --name-status 47c022494 20f5e43a2` 追溯。

#### 验证结果

- 格式与空白：`gofmt -w`/`gofmt -l`（全部 21 个变更 `.go` 文件，无格式差异）、`git diff --cached --check` 通过，全仓无冲突标记、无临时文件残留。
- 根模块编译：`go build ./... && go test ./... -run '^$' -count=1` 全部包编译通过（首次运行与 `bun run build` 并发重写 `web/dist/static/js/async/*` 冲突，构建完成后重跑全部通过）。
- 定向与包 Go 测试（均退出码 0）：
  - `go test ./model -run 'Test.*Pricing|Test.*Ability|Test.*Task' -count=1`：`PASS`（`0.894s`）。
  - `go test ./controller -run 'Test.*Model|Test.*Channel|Test.*Plugin|Test.*Pricing|Test.*Task' -skip 'TestRelayKeepAlive' -count=1`：`PASS`（`4.842s`；跳过既有 `TestRelayKeepAlive*` nil-Redis panic 基线）。
  - `go test ./pkg/jsplugin ./setting/billing_setting ./relay/helper ./relay -count=1`：`PASS`（`pkg/jsplugin` `0.603s`、`setting/billing_setting` `0.922s`、`relay/helper` `3.669s`、`relay` `1.028s`）。
  - `go test ./service -run 'Test.*Task|Test.*Billing|Test.*Quota' -count=1`：`PASS`（`1.796s`）。
  - `go test ./middleware -run 'Test.*Task|Test.*Distribute|Test.*Plugin' -count=1`：`PASS`（`1.575s`）。
  - `go test . -count=1`：`PASS`（`0.959s`）。
- 真实三库验证（针对 `model/ability.go` 中 `enabledPricingAbilities` SQL 改动；使用 OrbStack Docker 临时容器与独立验证程序 `scratch/dbcheck.go`，验证双次 `model.InitDB()` 幂等性、`GetAllEnableAbilityWithChannels` 校验 `TaskSetting`/`PluginSettings`、`PricedTaskModels`、`GetModelPricingSnapshot`、`GetModelPricingIssues`）：
  - SQLite `3.50.4`：`DB_CHECK_OK rows=117 priced=map[dbcheck-task-model:false] ordinary_ids=[99102] issues=1`。
  - MySQL `8.4.13`：`DB_CHECK_OK rows=3 priced=map[dbcheck-task-model:false] ordinary_ids=[99102] issues=1`。
  - PostgreSQL `18.7`（`aarch64-unknown-linux-musl`）：`DB_CHECK_OK rows=3 priced=map[dbcheck-task-model:false] ordinary_ids=[99102] issues=1`。
  - 验证完成后临时容器均已删除（无残留容器）。
- 前端校验与构建：
  - `bun run i18n:sync`：7 份语言文件均合法且为 `8000` 个键，全部 `missing=0`、`extras=0`，18 个上游新增键在 7 语中均完全一致；未翻译计数与基线一致（`ja: 5`、`ru: 7`、`zh: 3`，其余为 `0`）。
  - `bunx oxfmt -c .oxfmtrc.json --write/--check`（22 个变更 TS/TSX 文件）：全部通过。
  - `bunx oxlint -c .oxlintrc.json`（22 个变更 TS/TSX 文件）：1 个既有 warning（`model-pricing-core.ts:293` 未使用变量 `specRows`）与 1 个既有 error（`model-pricing-panel.tsx:86` `set-state-in-effect`，合并未改动该 `useEffect`）。
  - 定向 Vitest：
    - `plugin-pricing.test.tsx`：`28/28` 通过。
    - `pricing.test.ts`、`task-group-pricing-editor.test.tsx`、`src/i18n`：全部通过。
    - `detail-preview.test.tsx`：单独复跑 `35/35` 通过（首次并发执行时 `admin=true` 弹窗用例出现 1 次 jsdom 渲染时序波动）。
  - 既有基线（未由本次合并引入，本次未改动）：
    - `channel-test-dialog-endpoints.test.tsx`（4 个用例）失败：`TypeError: getPageNumbers is not a function`（因仓库既有 `web/src/lib/utils.js` 遮蔽 `utils.ts` 导出，与 `pricing-sync.test.tsx` / `access-tokens-card.test.tsx` 为同一已知基线）。
    - 扩展运行 `src/features/model-pricing/__tests__/` 与 `src/features/system-settings/models/__tests__/`（19 个文件）：9 通过 / 10 失败（170 passed / 47 failed），均属既有基线问题（`happy-dom` 缺失、本地 `imageSpecPrices` 参数错位导致 `editor-currency`/`editor-layout` 失败、`model-pricing-snapshots.test.ts`、`task-pricing-copy.test.tsx`、`group-pricing-decimals.test.tsx`、`group-settings.test.tsx`、`save-errors.test.tsx` 以及 `getPageNumbers`）。
  - 生产构建：`cd web && DISABLE_ESLINT_PLUGIN='true' bun run build` 通过（`27.5s`，总计 `69067.6 kB`，gzip `21492.6 kB`）。

#### 发布与工作流

- 版本：`v1.1.231`（在合并记录提交 `fde599cb9` 之后通过 `chore(release): bump version to v1.1.231` 更新 `VERSION`）
- 标签：`v1.1.231`（轻量 tag，打在版本提交 `225b9b22301672d1cac6e8f00ac180af7aae23e3` 上）
- 推送：`main_sunnchao` 分支与 `v1.1.231` tag（`225b9b223`）推送至 `origin`
- 工作流监测（tag 触发；未补跑上一版本 `v1.1.230` 的旧 Release run `52723455915`）：
  - `Release (Linux, macOS, Windows)` — run `52730556116`（https://github.com/sunnchao/new-api/actions/runs/52730556116）：部分成功（整体 `failure`）。`Linux Release`（job `163198727681`，4m00s，含 amd64 无 AVX 启动校验、arm64、checksums 与 `THIRD-PARTY-LICENSES.md`）与 `Windows Release`（job `163198727632`，4m49s）均一次性成功并已发布至 `v1.1.231` Release（https://github.com/sunnchao/new-api/releases/tag/v1.1.231，发布于 `2026-12-30T10:29:51Z`，含 `new-api-v1.1.231`、`new-api-arm64-v1.1.231`、`new-api-v1.1.231.exe`、`checksums-linux.txt`、`checksums-windows.txt` 与 `THIRD-PARTY-LICENSES.md`）；`macOS Release`（job `163198727369`）因 GitHub 托管 macOS arm64 runner 容量不足未分配到机器（`steps: 0`，于 `2026-12-30T10:41:00Z` 满 15m01s 后 `cancelled`，报错 `The job was not acquired by Runner of type hosted even after multiple attempts`，附注 `Due to capacity constraints, jobs targeting macOS arm64 runners may experience longer queue times.`），待 GitHub runner 容量恢复后可执行 `gh run rerun 52730556116 -R sunnchao/new-api --failed` 补齐 macOS 产物。
  - `Publish Docker image (Multi-arch)` — run `52730556114`（https://github.com/sunnchao/new-api/actions/runs/52730556114）：一次性全部成功（amd64 job `163198727249` 5m31s、arm64 job `163198727601` 6m34s 镜像构建推送与 Docker Hub / GHCR 多架构 manifest job `163202326586` 0m16s 均成功）。
  - `Build Electron App` — run `52730556140`（https://github.com/sunnchao/new-api/actions/runs/52730556140）：整体 `success`（`build (windows-latest)` job `163198727537`，9m55s，已生成 workflow artifact `windows-build`，ID `18232696944`、277529528 bytes、`sha256:579d8732828422dbce0ebcf0ec1426db985a7149d5b52779f685bd81cc8a3748`；`release` job `163204114284`，0m08s；产物目前仅保留在 Actions artifact 中，未出现在 GitHub Release 的 6 个附件列表中）。

### 2026-12-30 — 合并额度迁移消耗日志优化到 main_sunnchao（版本 v1.1.232）

#### 基本轨迹

- 合并提交：`3113f5345ae53ac5b46c067e485fd4dd0afa4a89` — `Merge sunnchao/migration-log-consume into main_sunnchao`
- 合并前本地 HEAD / `origin/main_sunnchao`：`39f355fdc1d0efe5255a244ba4d5df5e50a428cb`（`docs: record v1.1.231 workflow results in merge SOP`）
- 源分支 `sunnchao/migration-log-consume` HEAD：`e74734c7391dd43b10024527e8ddddc660d5dc36`（`fix(sub2api): record balance migration user log as consume type`）
- merge-base：`076611ecbbb024b187c7219e118989f67633225f`（`chore(release): bump version to v1.1.230`）
- 变更规模：13 个文件，`+699 / -35`（仅包含源分支该单一提交；未合入/触碰 `sunnchao/usage-log-client-name`、`upstream/main` 及 `.github/workflows/docker-test-image.yml`）

#### 合入提交清单

- `e74734c73` fix(sub2api): record balance migration user log as consume type

#### 冲突文件与解决方案

- 本次合并无冲突文件（0 个冲突）。
- 复核 3 个与 `v1.1.231` 上游同步重叠的自动合并文件，确认双方改动语义完整保留：
  - `web/src/features/usage-logs/components/dialogs/details-dialog.tsx`：保留 `v1.1.231` 的 `Price source` / `Usage source` 与渠道测试估算提示，同时合入 `isBalanceMigration` 分支（隐藏计时、屏蔽旧版充值审计警告、展示 `Balance migration` 详情区块并跳过 `BillingBreakdown`）。
  - `web/src/features/usage-logs/components/__tests__/detail-preview.test.tsx`：保留 `v1.1.231` 的渠道测试估算及 `task_price_source`/`task_price_model` 用例，同时合入迁移消耗日志列/多语言/详情弹窗及历史充值类型迁移日志用例。
  - `web/src/features/usage-logs/types.ts`：保留 `task_price_source`、`task_price_model`、`is_channel_test` 字段，同时新增 `migration_id`、`app_name`、`target_origin`、`target_account_id`、`amount_quota`、`amount_usd`、`balance_before_quota`、`balance_after_quota`。

#### 合并复核说明

- 方案 A 行为复核：`model/sub2api_balance.go` 的 `recordSub2APIMigrationLog` 将迁移用户日志类型由 `LogTypeTopup`（`1`）改为 `LogTypeConsume`（`2`），保持 `logs.quota = 0` 以免污染 `/api/log/stat` 与 `/api/log/self/stat` 的 `SUM(quota)` 及触发 32 位日志表列溢出；精确迁移金额保存在 `content` 和 `other.amount_quota` / `other.amount_usd`，直写 `createLog` 保留 `LogConsumeEnabled = false` 下的财务记录且不污染 `CacheQuotaData`。
- 前端展示复核：`web/src/features/usage-logs/lib/format.ts` 新增 `isBalanceMigrationLog` 与 `getDisplayLogQuota`；桌面列、移动端卡片、`LogCostDisplay`、详情弹窗与 CSV 导出在保持非 API 调用列为空（隐藏 `#0` 渠道、空模型、流式与耗时）的前提下读取 `other.amount_quota` 展示迁移金额。
- 已按门禁要求查阅 `.agents/rules/billing.md`、`web/AGENTS.md` 与 `.agents/skills/i18n-translate/SKILL.md`；本次无新增/修改语言包键值，8 个迁移相关 i18n 键在全部 7 个语种中均已存在。

#### 验证结果

- 格式与空白：`gofmt -l model/sub2api_balance.go controller/sub2api_oauth_migration_test.go` 与 `git diff --cached --check` 均通过；`web/` 11 个变更 TS/TSX 文件 `bunx oxfmt -c .oxfmtrc.json --check` 全部通过。
- Go 构建与测试（Go `1.26.12`）：
  - `go build ./...` 与 `go test ./... -run '^$' -count=1`：全部包编译通过（先完成前端构建，无 `web/dist` 竞态）。
  - `go test ./controller -run '^TestSub2API' -v -count=1`：`12/12` 通过（`2.583s`，含 `TestSub2APIBalanceValidationConcurrencyTimeoutAndLedgerConsistency` 与新增 `TestSub2APIMigrationLogTypeQueryAndStats`）。
  - `go test ./controller -run 'Test.*Log' -skip 'TestRelayKeepAlive' -count=1`：`PASS`（`7.661s`；跳过既有 `TestRelayKeepAlive*` nil-Redis panic 基线）。
  - `go test ./model -run 'Test.*(Log|Sub2API|Quota|Stat)' -count=1`：`PASS`（`2.887s`）。
  - `go test ./service -run 'Test.*(Billing|Quota|Log)' -count=1`：`PASS`（`4.789s`）。
  - `go test . -count=1`：`PASS`（`0.860s`）。
- 真实三库验证（独立临时程序，仅连本地 SQLite 及 OrbStack 临时 Docker 容器，MySQL 与 PostgreSQL 使用独立主库与日志库；双次 `model.InitDB()`/`model.InitLogDB()` 验证幂等性，验证迁移扣款、幂等重放不重复写日志、`LogTypeConsume` 总数 `2`、`LogTypeTopup` 总数 `0`、`SumUsedQuota == 12345` 不被污染以及 `LogConsumeEnabled = false` 仍落盘第 3 条消费日志；测毕已清理全部临时容器与 `.db` 文件）：
  - SQLite `3.50.4`：`DB_CHECK_OK engine=sqlite version=3.50.4 consume_total=3 topup_total=0 sum_quota=12345 user_quota=8000000`。
  - MySQL `8.4.13`：`DB_CHECK_OK engine=mysql version=8.4.13 consume_total=3 topup_total=0 sum_quota=12345 user_quota=8000000`。
  - PostgreSQL `18.7`：`DB_CHECK_OK engine=postgres version=18.7 consume_total=3 topup_total=0 sum_quota=12345 user_quota=8000000`。
- 前端校验与构建：
  - `bun run i18n:sync`：7 个语种各 `8000` 键，全部 `missingCount: 0`、`extrasCount: 0`，未翻译计数与基线一致（`ja: 5`、`ru: 7`、`zh: 3`，其余 `0`），7 份 locale JSON 无 diff，已还原 `_reports/` 并删除 `_sync-report.json`。8 个迁移 UI 键在 7 语种中均存在。
  - `bunx oxlint -c .oxlintrc.json`（11 个变更文件）：`6 warnings`、`1 error`，均为 `HEAD` 既有基线（`mobile-card.test.tsx:72` `react(incompatible-library)` `useReactTable()`，以及 `common-logs-columns.tsx` 6 处既有未使用导入）。
  - `bun check -b`：总计 `103` 条既有 TS 诊断（与 `v1.1.229` 基线一致），其中 `src/features/usage-logs/` 含 7 条既有错误（`quota-adjustment.test.tsx`、`reject-reason.test.tsx`、`export.test.ts:25` 缺 `request_ip` 与 `common-logs-columns.tsx` 4 条既有未使用导入）；无新增错误。
  - 定向 Vitest（4 个受影响测试文件）：`4/4` 文件、`78/78` 用例全部通过（`export.test.ts` `7`、`cost-display.test.tsx` `16`、`mobile-card.test.tsx` `17`、`detail-preview.test.tsx` `38`）。
  - 扩展 Vitest `src/features/usage-logs src/i18n`：`27/30` 文件、`497/512` 用例通过；3 个未改动文件失败均属既有基线（`audit/__tests__/viewer.test.tsx` 12 例 `getPageNumbers is not a function`、`log-type-filter.test.tsx` 1 例 `constants.ts` 重复 `System` 标签、`mobile-filter.test.tsx` 2 例 `本月` 预设标签断言）。
  - 生产构建：`cd web && DISABLE_ESLINT_PLUGIN='true' VITE_REACT_APP_VERSION=v1.1.232 bun run build` 通过（总计 `69069.0 kB`，gzip `21492.9 kB`）；注：`web/rsbuild.config.ts` 未通过 `source.define` 注入 `import.meta.env.VITE_REACT_APP_VERSION`，与 `v1.1.231` 既有行为一致，因此 `dist/` 中不含字面量 `v1.1.232` 字符串。

#### 发布与工作流

- 版本：`v1.1.232`（在合并记录提交 `306898f5c9776636200d427e2763f98136f26297` 之后通过 `chore(release): bump version to v1.1.232` 更新 `VERSION`）
- 标签：`v1.1.232`（轻量 tag，打在版本提交 `9ffe490c5adda2f5135898cd263bbc40fc964478` 上）
- 推送：`main_sunnchao` 分支与 `v1.1.232` tag（`9ffe490c5`）推送至 `origin`
- 工作流监测（tag 触发）：
  - `Publish Docker image (Multi-arch)` — run `52745487562`（https://github.com/sunnchao/new-api/actions/runs/52745487562）：整体 `success`（总耗时 `7m03s`；`Build & push (amd64) [native]` job `163249065405` `6m35s`、`Build & push (arm64) [native]` job `163249065885` `5m43s`、`Create multi-arch manifests (Docker Hub)` job `163252690462` `0m14s` 均一次性成功）。
    - 独立核验 `ghcr.io/sunnchao/new-api` 与 `docker.io/sunchaowang/new-api` 的 `:v1.1.232` 与 `:latest`，4 个引用均一致：
      - OCI Index digest：`sha256:2cac2de41e4d1793adbd5b543767b406f639f91ad01ab3956e099dcc75458458`
      - `linux/amd64` manifest digest：`sha256:b6a3da2e0b091fe17d511514de227061d49b3dc8f1a778e2a5b584ab314164b9`
      - `linux/arm64` manifest digest：`sha256:76a764abedd0d0345d1c012d8ffd28dadfa34d70422bff3082356dd683ae1ae6`
      - 4 个引用双架构标签均为 `org.opencontainers.image.version=v1.1.232`、`org.opencontainers.image.revision=9ffe490c5adda2f5135898cd263bbc40fc964478`。
  - `Release (Linux, macOS, Windows)` — run `52745487427`（https://github.com/sunnchao/new-api/actions/runs/52745487427）：部分成功（整体 `failure`，总耗时 `15m02s`）。`Linux Release`（job `163249064968`，`4m27s`，含 amd64 无 AVX 启动校验与 arm64）与 `Windows Release`（job `163249065498`，`6m53s`）均一次性成功并发布至 `v1.1.232` Release（https://github.com/sunnchao/new-api/releases/tag/v1.1.232，发布于 `2026-12-30T12:04:50Z`，含 6 个附件：`new-api-v1.1.232`、`new-api-arm64-v1.1.232`、`new-api-v1.1.232.exe`、`checksums-linux.txt`、`checksums-windows.txt` 与 `THIRD-PARTY-LICENSES.md`）；`macOS Release`（job `163249065266`）因 GitHub 托管 macOS arm64 runner 容量不足未分配到机器（`steps: 0`，`12:00:21Z -> 12:15:22Z`，满 `15m01s` 后 `cancelled`，报错 `The job was not acquired by Runner of type hosted even after multiple attempts`，附注 `Due to capacity constraints, jobs targeting macOS arm64 runners may experience longer queue times.`），待容量恢复后可执行 `gh run rerun 52745487427 -R sunnchao/new-api --failed` 补齐 macOS 产物。
  - `Build Electron App` — run `52745487557`（https://github.com/sunnchao/new-api/actions/runs/52745487557）：整体 `success`（总耗时 `7m48s`；`build (windows-latest)` job `163249065485` `7m30s`，已生成 workflow artifact `windows-build`，ID `18238936580`、`277530165` bytes、`sha256:de228d373c5d3abb89ad2ef4d5eccdc95a99881693481c20c094e0be1ada30f2`；`release` job `163253141033` `0m10s`，日志显示 `Pattern 'windows-build/*' does not match any files`，产物仅保留在 Actions artifact 中，未出现在 GitHub Release 的 6 个附件列表中，与 `v1.1.230`/`v1.1.231` 既有行为一致）。

### 2026-12-31 — 合并 upstream/main 到 main_sunnchao（版本 v1.1.233）

#### 基本轨迹

- 合并提交：`ab77d65da`（`ab77d65da868332b091599f4f85651834ea39986`） — `Merge upstream/main into main_sunnchao`
- 合并前本地 HEAD / `origin/main_sunnchao`：`7f2cb6824`（`Merge sunnchao/fix-campaign-tier-placeholder (edac2b456) into main_sunnchao`）
- 上游 HEAD：`ad9c70abc`（`feat(plugin): add OIDC verification, refresh gating, and relay fixes for provider plugins (#8896)`）
- merge-base：`910718fc6`
- 上一次上游同步：`20f5e43a2`（将 `910718fc6` 合入本地 `47c022494`）
- 合并前本地独有提交（自上次上游同步以来，first-parent）：
  - `fde599cb9` `docs: record v1.1.231 upstream merge in merge SOP`
  - `225b9b223` `chore(release): bump version to v1.1.231`
  - `39f355fdc` `docs: record v1.1.231 workflow results in merge SOP`
  - `3113f5345` `Merge sunnchao/migration-log-consume into main_sunnchao`
  - `306898f5c` `docs: record v1.1.232 balance migration consume log merge in merge SOP`
  - `9ffe490c5` `chore(release): bump version to v1.1.232`
  - `e208feba3` `docs: record v1.1.232 workflow results in merge SOP`
  - `859a93bec` `Merge sunnchao/topup-campaign-sub-analysis into main_sunnchao`
  - `2e032d4e5` `Merge sunnchao/fix-campaign-tier-placeholder into main_sunnchao`
  - `7f2cb6824` `Merge sunnchao/fix-campaign-tier-placeholder (edac2b456) into main_sunnchao`
- 上游新增提交：4 个，涉及 78 个文件，`+3796 / -727`
- 合并提交相对本地第一父提交：78 个文件，`+3796 / -727`
- 上游最新 Tag / Release：仍为 `v1.0.0-rc.53`（无新 Tag / Release）

#### 上游提交清单（`910718fc6..ad9c70abc`）

- `cd0904d97` feat(alibaba): add qwen-image-3.5 to task plugin (#8903)
- `51887d1e5` Separate channel recovery checks from active inspections (#8909)
- `86133fd17` fix(gemini): preserve request-level cacheControl in native requests (#8912)
- `ad9c70abc` feat(plugin): add OIDC verification, refresh gating, and relay fixes for provider plugins (#8896)

#### 冲突文件与解决方案

| 文件 | 解决方案 |
| --- | --- |
| `web/src/i18n/locales/{en,fr,ja,ru,vi,zh,zh-TW}.json`（共 7 个） | 两侧新增键零重叠（本地 +210 键，上游 +20 键）。按 `.agents/skills/i18n-translate/SKILL.md` 规范，恢复 `--ours` 基线（8082 键/语种）后通过临时 `web/scripts/add-missing-keys.mjs` 写入全部 7 语种 20 个上游新增键（共 140 条翻译）并执行 `bun run i18n:sync`，合并后各语种均为 8102 键且 `missingCount: 0`、`extrasCount: 0`、占位符一致；随后删除临时脚本与 `_sync-report.json` 并还原 `_reports/`。 |

- 其余 11 个本地与上游重叠的文件均自动合并通过（0 个内容冲突）。

#### 合并复核说明

- 本次合并涉及任务插件（`plugins/tasks/alibaba/plugin.js`）、提供商插件契约（`pluginkit/`）、多语种文案与前端系统设置/渠道界面，已按门禁完整查阅 `.agents/rules/billing.md`、`pluginkit/v1.md`、`web/AGENTS.md` 以及 `.agents/skills/{i18n-translate,shadcn-ui,vercel-react-best-practices}/SKILL.md`。
- 本次合并无新增或删除本地特性；已逐一核对全部 11 个自动合并重叠文件，确认本地定制与上游新增完整共存：
  - `.env.example`：保留 `SUB2API_SSO_ENABLED` 等本地变量，合入上游弃用环境变量说明与 `CHANNEL_UPDATE_FREQUENCY` 注释修正。
  - `AGENTS.md`：保留本地 `Feature-local frontend i18n` 约定，合入上游插件最小契约与实体规则。
  - `controller/channel-test.go`：保留 `input.UsingGroup = info.UsingGroup`，合入 `resolveChannelTestModel`、`outcome.model`、`upstreamStatus` 与 `RecoveryFailures` 恢复失败记录。
  - `controller/option.go`：保留 `GitHubMinimumAccountAgeDays`、`GroupModelBilling`、`billing_setting.image_spec_price`，合入 `channel_monitor` 节点生效状态返回。
  - `main.go`：保留 `configureTrustedProxies`、`SyncTopicSub2APIOAuth` 与 `ReloadSub2APIOAuthCache`，合入上游旧环境变量弃用告警日志。
  - `model/channel.go`：保留 `ContainsGroup` 与 `ApplyGroupFilter`，合入 `applyMultiKeyStatusAtIndex`、`RecoverAutoDisabledChannel` 与状态变更并发保护。
  - `pluginkit/v1.d.ts` / `pluginkit/v1.md`：保留本地 `billing.requestRules.fixedPriceUnit` 声明与文档，合入 `verifyOIDCIdToken`、`refreshNotBefore`、最小契约规则与 `convertRequest` 错误返回说明。
  - `relay/channel/providerplugin/adaptor.go`：保留 `service.PluginUpstreamErrorHeader`，合入 `convertRequestError`（4xx 跳过重试与封禁、隔离 `clientDetail`）。
  - `relay/common/relay_info.go`：保留 `SubscriptionBillingMode`，合入 `RouteDisablesPassThrough`、`UsePassThroughBody()` 与 `RemoveDisabledFieldsForAttempt`。
  - `web/src/features/system-settings/types.ts`：保留 `GitHubMinimumAccountAgeDays`、`billing_setting.image_spec_price`、`WaffoPancakeUnitPrice`、`topup_campaign_setting.*`，合入 `SystemOptionsResponse.channel_monitor`。
- 上游变更摘要：
  - `cd0904d97`（`#8903`）：阿里云百炼任务插件新增 `qwen-image-3.5`（`maxN: 6`、`maxInput: 10`，加入 `QWEN_IMAGE3_MODELS`，透传 `consistent_edit` 与 `force_rgba` 布尔参数，复用 `QWEN_IMAGE_LIMITS[...].maxInput` 约束 `usage.input_image_count`）。
  - `51887d1e5`（`#8909`）：拆分渠道主动巡检与自动停用恢复检测调度，新增 `monitor_setting.channel_recovery_minutes`（为 0 时沿用生效测试间隔）与 `CreatePlannedSystemTask` 过期计划丢弃保护，恢复时尊重手动禁用，后台展示当前节点生效配置与未恢复原因。
  - `86133fd17`（`#8912`）：Gemini 原生请求 DTO `GeminiChatRequest` 新增 `CacheControl`（兼容 `cache_control` 蛇形字段解析）。
  - `ad9c70abc`（`#8896`）：提供商插件新增 `utils.verifyOIDCIdToken`（仅 `login`/`refresh` 可用，强校验 HTTPS 与 `allowedHosts`/TLS/无重定向）、`refreshNotBefore` 刷新门控、`relogin` 凭证替换与多密钥精确索引状态更新、`convertRequest` 客户端错误透传、`UsePassThroughBody()` 路由禁用透传与空模型跳过生成 `abilities`。
- 全量变更清单可用 `git diff --name-status 7f2cb6824 ab77d65da` 追溯。

#### 验证结果

- 格式与空白：`gofmt -l`（52 个变更 `.go` 文件）、`git diff HEAD --check` 与 `git diff --cached --check` 均通过（无格式/空白错误、无冲突标记）；`common/log_text.zh-CN.json` JSON 校验通过。
- 独立子模块（`GOWORK=off`）：
  - `pluginkit`：`go build ./... && go test ./... -count=1` 通过（`3.797s`）。
  - `relaykit`：`go build ./... && go test ./... -count=1` 全部子包通过。
- 根模块编译：`go build ./... && go test ./... -run '^$' -count=1` 全部包编译通过（前端生产构建先行完成，无 `web/dist` 竞态）。
- 定向与包 Go 测试（均退出码 0）：
  - `go test ./plugins -run 'TestAlibaba' -v -count=1`：`PASS`（`0.937s`，含 `qwen-image-3.5` 用例）。
  - `go test ./plugins ./pkg/jsplugin ./setting/operation_setting ./relay/channel/providerplugin ./relay/channel/claude ./relay/common ./relay/helper ./relay -count=1`：全部通过（`plugins` `1.684s`、`pkg/jsplugin` `0.480s`、`setting/operation_setting` `0.359s`、`providerplugin` `0.772s`、`claude` `0.761s`、`relay/common` `0.434s`、`relay/helper` `3.565s`、`relay` `1.076s`）。
  - `go test ./router -run 'Test.*Plugin|Test.*Provider|Test.*ConvertRequest' -v -count=1`：`PASS`（`9.066s`，含新增 `TestHeaderlessSSEStreamConversionAndNDJSONFallback`、`TestConvertRequestClientErrorReturns4xxWithoutRetryOrBan`、`TestConvertingProviderRoutesBypassPassThroughAndGlobalUpgrade`）。
  - `go test ./service -run 'TestProviderPlugin|TestSystemTask|TestChannel|TestOIDC' -count=1`：`PASS`（`0.819s`）；`go test ./service -run 'TestRefresh|TestRevoke|TestCredential|TestScheduled|TestPluginOIDC|TestRelogin|TestMultiKeyRelogin|TestPluginLogin' -count=1`：`PASS`（`6.407s`）。
  - `go test ./controller -run 'TestChannel|TestProviderPlugin|TestSystemTask|TestOption' -skip 'TestRelayKeepAlive' -count=1`：`PASS`（`1.197s`；跳过既有 `TestRelayKeepAlive*` nil-Redis panic 基线）。
  - `go test ./model -run 'TestPlannedSystemTask|TestSystemTask|TestRequestPolicy|TestRecoverAutoDisabledChannel|TestAddAbilitiesSkipsEmptyModels|TestScheduledChannel|TestUpdateChannelOtherInfo|TestChannel' -count=1`：`PASS`（`0.675s`）；`go test . -count=1`：`PASS`（`0.836s`）。
- 真实三库验证（SQLite `3.50.4`、临时 OrbStack 容器 MySQL `8.4.13` 与 PostgreSQL `18.7`；首次运行因 MySQL TCP 尚未完成初始化出现 `driver: bad connection`，确认 TCP 横幅就绪后完整重跑通过；测毕已删除临时容器 `newapi-merge-mysql-233` 与 `newapi-merge-pg-233` 并确认无残留）：
  - `model` 三库矩阵：`TestBatchSetChannelTagDatabaseMatrix`、`TestChannelOtherInfoWritesKeepConcurrentChanges`、`TestAutoDisableKeepsManualDisable`、`TestRecoverAutoDisabledChannelKeepsConcurrentManualDisable`、`TestAutoDisableOfAScheduledPluginKey`、`TestRequestPolicyDatabaseMatrix`、`TestPlannedSystemTaskDatabaseMatrix`、`TestSystemTaskHistoryDatabaseMatrix` 全部通过（`3.923s`）；`TestAddAbilitiesSkipsEmptyModels` 三库均通过（SQLite `0.01s`、MySQL `0.72s`、PostgreSQL `0.15s`）；`TestScheduledChannelDatabaseRowLock` MySQL（`0.89s`）/ PostgreSQL（`0.29s`）通过（SQLite 按设计使用进程锁跳过）。
  - `controller` 三库矩阵：`TestPluginReadDatabaseMatrix`、`TestProviderChannelManagementDatabaseMatrix`（SQLite/MySQL/PostgreSQL 全子用例）及 `TestChannelTestSurfacesConvertRequestClientDiagnostic` 全部通过（`12.621s`）。
  - `service` MySQL/PostgreSQL 方言测试：`TestRefreshNotBeforeAndReloginCredentialReplacement`、`TestReloginRefreshRacingWithSuccessfulLoginPreservesEnabledChannel`、`TestMultiKeyReloginUpdatesCacheStatusAndTargetsExactIndex`、`TestScheduledOwnDisableDoesNotBecomeScanTrigger` 在 MySQL（`6.034s`）与 PostgreSQL（`2.185s`）均通过。
- 前端校验与构建：
  - `bun run i18n:sync`：7 语种均为 `8102` 键，`missingCount: 0`、`extrasCount: 0`，20 个上游新增键及占位符全部校验一致，未翻译计数维持基线（`ja: 5`、`ru: 7`、`zh: 3`，其余 `0`）。注：`find-missing-keys.mjs` 扫描到的 705 项来自各模块本地 `i18n.ts` 与旧 JSX 文件（符合 `AGENTS.md` 约定）。
  - `oxfmt -c .oxfmtrc.json --check`（13 个变更 TS/TSX 文件）：全部通过。
  - `oxlint -c .oxlintrc.json`（13 个变更 TS/TSX 文件）：`0 warnings`、`1 error`，为 `HEAD` 既有基线（`channel-health-section.tsx:264:7` `react(incompatible-library)` `form.watch`，`HEAD` 原第 307 行已存在）。
  - `bun check -b`：`103` 条既有错误（41 个文件），与 `v1.1.229`–`v1.1.232` 基线完全一致，本次变更文件无新增 TS 错误。
  - Vitest（7 个受影响测试套）：`5/7` 文件、`151/163` 用例通过（`languages.test.ts` `3`、`usage-log-headers.test.ts` `7`、`channel-health-layout.test.tsx` `4`、`settings.test.tsx` `20`、`channel-configuration.test.tsx` `116`，以及 `system-tasks-panel.test.tsx` 中 `1` 例通过）；其余 2 个文件（`system-tasks-panel.test.tsx` `6` 例、`channel-test-dialog-endpoints.test.tsx` `6` 例）全部 12 项失败均为已知基线 `TypeError: getPageNumbers is not a function`（`DataTablePagination` 受 `web/src/lib/utils.js` 遮蔽 `utils.ts` 导出影响）。
  - 生产构建：`cd web && DISABLE_ESLINT_PLUGIN='true' VITE_REACT_APP_VERSION=v1.1.233 bun run build` 通过（`12.7s`，总计 `69158.3 kB`，gzip `21517.4 kB`）。

#### 发布与工作流

- 版本：`v1.1.233`（在合并记录提交 `d4876795a` 之后通过 `chore(release): bump version to v1.1.233` 更新 `VERSION`）
- 标签：`v1.1.233`（轻量 tag，打在版本提交 `1282c98e53b907fffd236d2ce5c8bb1e124e15af` 上）
- 推送：`main_sunnchao` 分支与 `v1.1.233` tag（`1282c98e5`）推送至 `origin`
- 工作流监测（tag 触发）：
  - `Publish Docker image (Multi-arch)` — run `52947105969`（https://github.com/sunnchao/new-api/actions/runs/52947105969）：整体 `success`（总耗时 `6m52s`；`Build & push (amd64) [native]` job `163927296714` `6m19s`、`Build & push (arm64) [native]` job `163927297153` `5m35s`、`Create multi-arch manifests (Docker Hub)` job `163930332493` `0m17s` 均一次性成功）。
    - 独立核验 `ghcr.io/sunnchao/new-api` 与 `docker.io/sunchaowang/new-api` 的 `:v1.1.233` 与 `:latest`，4 个引用均一致：
      - OCI Index digest：`sha256:7366be7aae3bdf6281274fa9f9dca9d26b712e47c19df447569f20a37575874d`
      - `linux/amd64` manifest digest：`sha256:230ad1adb09ff3085da9d7deb245de18e00427c18355a5c337a0f2d20ce9661b`
      - `linux/arm64` manifest digest：`sha256:c0ec7e74e7c0ff1070be8e562fc74593136454c1a8e639f229a2eb8f10eb6352`
      - 4 个引用双架构标签均为 `org.opencontainers.image.version=v1.1.233`、`org.opencontainers.image.revision=1282c98e53b907fffd236d2ce5c8bb1e124e15af`。
  - `Release (Linux, macOS, Windows)` — run `52947105787`（https://github.com/sunnchao/new-api/actions/runs/52947105787）：部分成功（整体 `failure`，总耗时 `15m02s`）。`Linux Release`（job `163927295744`，`4m09s`，含 amd64 无 AVX 启动校验与 arm64）与 `Windows Release`（job `163927296136`，`5m11s`）均一次性成功并发布至 `v1.1.233` Release（https://github.com/sunnchao/new-api/releases/tag/v1.1.233，发布于 `2026-12-31T10:25:07Z`，含 6 个附件：`new-api-v1.1.233`、`new-api-arm64-v1.1.233`、`new-api-v1.1.233.exe`、`checksums-linux.txt`、`checksums-windows.txt` 与 `THIRD-PARTY-LICENSES.md`）；`macOS Release`（job `163927296159`）因 GitHub 托管 macOS arm64 runner 容量不足未分配到机器（`steps: 0`，`10:21:03Z -> 10:36:04Z`，满 `15m01s` 后 `cancelled`，报错 `The job was not acquired by Runner of type hosted even after multiple attempts`，附注 `Due to capacity constraints, jobs targeting macOS arm64 runners may experience longer queue times.`），待容量恢复后可执行 `gh run rerun 52947105787 -R sunnchao/new-api --failed` 补齐 macOS 产物。
  - `Build Electron App` — run `52947104950`（https://github.com/sunnchao/new-api/actions/runs/52947104950）：整体 `success`（总耗时 `7m24s`；`build (windows-latest)` job `163927293771` `7m07s`，已生成 workflow artifact `windows-build`，ID `18322602110`、`277669747` bytes、`sha256:93528c1ca8bd96b5ac8eab485153eeae526666c4ef46432cf789299a71f24e9c`；`release` job `163930647562` `0m08s`，日志显示 `Pattern 'windows-build/*' does not match any files`，产物仅保留在 Actions artifact 中，未出现在 GitHub Release 的 6 个附件列表中，与 `v1.1.230`–`v1.1.232` 既有行为一致）。

### 2026-12-31 — 合并 upstream/main 到 main_sunnchao（版本 v1.1.234）

#### 基本轨迹

- 合并提交：`dcfb9031f`（`dcfb9031fb8cc851c2ba56bdcc4e62308a9e59b2`） — `Merge upstream/main into main_sunnchao`
- 合并前本地 HEAD / `origin/main_sunnchao`：`d9fc27fca`（`docs: record v1.1.233 workflow results in merge SOP`）
- 上游 HEAD：`37faadbab`（`37faadbab7d2b6ea75bafe6dea8745b8ca2e112b`，`feat(doubao): add BytePlus model names (#8857)`）
- merge-base：`ad9c70abc`（`ad9c70abc23b8bc2f838f54c0e35147147c520fd`）
- 上一次上游同步：`ab77d65da`（将 `ad9c70abc` 合入本地 `7f2cb6824`）
- 合并前本地独有提交（自上次上游同步以来，first-parent）：
  - `d4876795a` `docs: record v1.1.233 upstream merge in merge SOP`
  - `1282c98e5` `chore(release): bump version to v1.1.233`
  - `d9fc27fca` `docs: record v1.1.233 workflow results in merge SOP`
- 上游新增提交：9 个，涉及 48 个文件，`+2403 / -165`
- 合并提交相对本地第一父提交：48 个文件，`+2421 / -184`
- 上游最新 Tag / Release：仍为 `v1.0.0-rc.53`（无新 Tag / Release）

#### 上游提交清单（`ad9c70abc..37faadbab`）

- `01e690421` Merge commit from fork（收紧上游请求目标相对路径与 base URL 拼接，防 scheme/authority/协议相对斜杠注入）
- `e9bff9318` Merge commit from fork（Epay RSA / epay2 改为服务端下单验签并补全回调与发起开关校验）
- `cd17b9113` Merge commit from fork（模型路径防穿越/双重编码/动作白名单校验、入口剥离 `?key=` 凭据并脱敏日志、各渠道适配器按段编码）
- `0c57f9301` perf(relay): avoid redundant inline media copies during Responses token estimation (#8910)
- `7d626581e` fix(relay): skip empty Claude text blocks in chat conversion (#8716)
- `a402a4286` fix(security): keep access token dialog hidden while verified write completes (#8908)
- `4ef3f2798` fix(system-tasks): fail running tasks that have no lock row (#8887)
- `1d25443b3` fix(doubao): allow 4k for seedance 2.5 (#8856)
- `37faadbab` feat(doubao): add BytePlus model names (#8857)

#### 冲突文件与解决方案

| 文件 | 解决方案 |
| --- | --- |
| `relay/mjproxy_handler.go` | 合并 `getMjRequestPath`：采用上游 `strings.Cut(rawTarget, "?")` 先拆分路径与查询串以安全改写 `/mj-` 前缀且不破坏查询串中的 `/mj/` 与原始参数顺序/编码，同时保留本地剥离内部 `mj_model` 查询参数逻辑（使用 `strings.SplitSeq` + `url.QueryUnescape` 仅剔除 `mj_model` 键值对，移除后无剩余参数时不保留尾部 `?`），并在 `relay/relay_task_test.go` 的 `TestGetMjRequestPathPreservesQueryAndBaseHost` 补充两条 `mj_model` 剥离回归用例。 |

- 其余 12 个本地与上游重叠的文件均自动合并通过（0 个内容冲突）。

#### 合并复核说明

- 本次合并涉及计费/令牌估算（`relay/request_billing.go`、`relay/helper/valid_request.go`、`relay/relay_task.go`、`relay/common/relay_info.go`）、豆包任务插件（`plugins/tasks/doubao/plugin.js`）、数据库系统任务锁清理（`model/system_task.go`）以及安全与支付前端组件，已按门禁完整查阅 `.agents/rules/billing.md`、`pluginkit/v1.md`、`web/AGENTS.md` 以及 `.agents/skills/{shadcn-ui,vercel-react-best-practices}/SKILL.md`。
- **重点核查 `e9bff9318`（Epay RSA / epay2 安全加固）与本地充值加赠活动/支付定制的交叉点**：
  - `controller/topup.go`（与上游无本地差异）：`RequestEpay` 补齐 `isPaymentComplianceConfirmed()` 与 `isEpayTopUpEnabled()` 前置拦截，改为先落盘 pending `TopUp` 订单再调用 `startEpayPurchase`（RSA 模式下服务端直连 `/api/pay/create` 且禁重定向、验签与 URL 协议校验后仅返回 jump URL 和空参数映射；确定失败标记订单 `failed`，传输不确定错误保持 `pending` 以便对账）。`EpayNotify` 及 `model/topup.go` 的 `RechargeEpay` / `ManualCompleteTopUp` 均未改变，6 处本地 `GrantTopupCampaignBonus` 充值加赠钩子完整保留，且 `TestTopupCallbackFlow*`、`TestTopupCampaign*`、`TestTokenTopUpSettlement`、`TestEpayRSAModeCreatesOrdersServerSide` 与 `TestEpayCallbacksRejectedWhenDisabled` 全部通过。
  - `controller/subscription_payment_epay.go`（自动合并重叠文件）：完整保留本地 `SubscriptionEpayNotify` 与 `SubscriptionEpayReturn` 中向 `model.CompleteSubscriptionOrder` 传入的第 5 参数 `c.ClientIP()`，同时合入上游 `startEpayPurchase` 服务端下单、不确定传输错误保留订单 pending，以及 `SubscriptionEpayNotify`/`SubscriptionEpayReturn` 的 `isEpayWebhookEnabled()` 开关校验。
  - 前端支付（`web/src/features/wallet/lib/payment.ts`、`use-payment.ts`、`web/src/features/subscriptions/components/dialogs/subscription-purchase-dialog.tsx`）：三处均无本地差异，合入上游 `isSafePaymentRedirectUrl`、`submitPaymentForm` 空参数走 `window.location.assign` 避免异步后弹窗拦截、以及订阅购买弹窗复用 `submitPaymentForm`；新增的 4 条提示键在全部 7 个语种 locale 文件（各 8102 键）中均已存在。
- 其余 11 个自动合并重叠文件核查均无语义回退：
  - `AGENTS.md`：保留本地 `Feature-local frontend i18n` 规则，合入上游请求目标与 base URL 拼接安全约定。
  - `constant/context_key.go`：保留本地自定义上下文键，新增 `ContextKeyGeminiQueryKey`。
  - `middleware/auth.go`：保留本地 `#` 令牌分隔、订阅专属分组放行（`IsGroupUnlockedBySubscription`）、`token_mj_model` / `ContextKeyBackupTokenGroup` 与 `MjAuth()`，合入入口剥离 Gemini `?key=` 查询凭据与 `RequestURI` 更新。
  - `middleware/distributor.go`：保留本地订阅分组放行与 `TokenBackupGroup`，合入 `ParseGeminiModelActionURL` 与 `ParseEngineEmbeddingsModelURL` 路径校验。
  - `relay/channel/gemini/adaptor.go` / `relay/channel/openai/adaptor.go`：分别保留本地 4K/8K `imageSize` 映射与 `PassThroughHeaderEnabled` 请求头透传，合入 `common.EncodeModelPath` 按段编码。
  - `relay/common/relay_info.go`：保留本地 `SubscriptionBillingMode`，合入 `SanitizeURLForLog`、`RequestRelativeURL` 及 `/pg` 路径规范化。
  - `relay/helper/valid_request.go`：保留本地图片 multipart `resolution` 解析，合入 Gemini 动作白名单校验。
  - `relay/relay_task.go`：保留本地任务表达式 `ExpressionGroup: info.UsingGroup` 与 `BillingGroup`，合入 `c.Request.URL.Path` 路由前缀判断。
  - `router/relay-router.go` / `router/web-router.go`：分别保留本地 `GroupClientRestriction()` / `MjAuth()` 与 Sub2API consent 安全响应头，合入 `ContextKeyGeminiQueryKey` 检测与 `c.Request.URL.Path` 前缀匹配。
- 全量变更清单可用 `git diff --name-status d9fc27fca dcfb9031f` 追溯。

#### 验证结果

- 格式与空白：`gofmt -l`（所有变更 `.go` 文件）、`git diff --check`、`git diff --cached --check` 均通过，全仓无冲突标记；4 条新增引用的支付/提示键在 7 语种 locale JSON（各 `8102` 键）中缺失数均为 `0`。
- 独立子模块（`GOWORK=off`，Go `1.26.12`）：
  - `relaykit`：`go build ./... && go test ./... -count=1` 全部子包通过（含 `relaykit/dto` `0.998s`、`claude_messages` `0.979s` 等）。
  - `pluginkit`：`go build ./... && go test ./... -count=1` 通过（`2.535s`）。
  - `tokenkit`：`go build ./... && go test ./... -count=1` 通过（`0.724s`）。
- 根模块编译：`go build ./... && go test ./... -run '^$' -count=1` 全部包编译通过（前端生产构建先行完成，无 `web/dist` 竞态）。
- 定向与包 Go 测试（均退出码 0）：
  - `go test ./common ./middleware ./plugins ./relay/common ./relay/helper ./relay/channel/baidu ./relay/channel/cloudflare ./relay/channel/gemini ./relay/channel/newapi ./relay/channel/openai ./relay/channel/replicate ./relay/channel/sub2api ./relay/channel/vertex ./relay ./router . -count=1`：全部通过（`common` `1.560s`、`middleware` `2.707s`、`plugins` `1.849s`、`relay/common` `0.547s`、`relay/helper` `3.671s`、`gemini` `0.949s`、`openai` `1.050s`、`sub2api` `0.969s`、`vertex` `0.879s`、`relay` `1.060s`、`router` `10.062s`、根包 `0.777s`）。
  - `go test ./controller -run 'TestEpay|TestPayment|TestTopUp|TestTopup|TestSubscription|TestStripe|TestWaffo|TestPancake' -count=1`：全部通过（`5.696s`，含 `TestEpayRSAModeCreatesOrdersServerSide`、`TestEpayCallbacksRejectedWhenDisabled`、`TestTopupCallbackFlow*`、`TestTokenTopUpSettlement`、`TestTopupCampaign*`）。
  - `go test ./model -run 'Test.*SystemTask|Test.*TopUp|Test.*Topup|Test.*Subscription' -count=1`：全部通过（`0.704s`）。
- 真实三库验证（SQLite `3.50.4`、临时 OrbStack 容器 MySQL `8.4.13` 与 PostgreSQL `18.7`；测毕已清理全部临时容器 `newapi-merge-mysql-234` 与 `newapi-merge-pg-234` 并确认无残留）：
  - `go test ./model -run 'TestExpireStaleSystemTaskLocksFailsLocklessRunDatabaseMatrix|TestPlannedSystemTaskDatabaseMatrix|TestSystemTaskHistoryDatabaseMatrix' -v -count=1`：三库全部通过（`3.011s`；`TestExpireStaleSystemTaskLocksFailsLocklessRunDatabaseMatrix` SQLite `0.00s` / MySQL `0.77s` / PostgreSQL `0.26s`；`TestPlannedSystemTaskDatabaseMatrix` SQLite `0.00s` / MySQL `0.61s` / PostgreSQL `0.18s`；`TestSystemTaskHistoryDatabaseMatrix` SQLite `0.00s` / MySQL `0.42s` / PostgreSQL `0.16s`）。
- 前端校验与构建：
  - `cd web && bunx oxfmt -c .oxfmtrc.json --check`（8 个变更 TS/TSX 文件）：全部通过（`208ms`）。
  - `cd web && bunx oxlint -c .oxlintrc.json`（8 个变更 TS/TSX 文件）：`0 warnings`、`2 errors`，均为 `HEAD` 未改动行既有基线（`subscription-purchase-dialog.tsx:74:7` `react(set-state-in-effect)` 与 `access-tokens-card.tsx:92:15` `react(purity)` `Date.now()`）。
  - `cd web && bun check -b`：`103` 条既有 TS 错误，与 `v1.1.229`–`v1.1.233` 基线完全一致，本次变更文件无新增 TS 错误。
  - Vitest（受影响测试套）：`access-token-create-dialog.test.tsx` `9/9` 通过、`payment.test.ts` `6/6` 通过、`payment-icons.test.tsx` `4/4` 通过、`use-payment.test.ts` `4/4` 通过、`recharge-minimum.test.tsx` `3/3` 通过、`copy.test.tsx` `4/4` 通过、`access-tokens-card.test.tsx` `15/17` 通过（含上游新增用例 `keeps the edit dialog hidden while saving verified permission changes`；其余 2 项失败均为 `HEAD` 既有基线 `TypeError: getPageNumbers is not a function`，`DataTablePagination` 受 `web/src/lib/utils.js` 遮蔽影响；`scheduled-subscription.test.ts` 使用 `node:test`，标准输出 `3/3` 通过）。
  - 生产构建：`cd web && DISABLE_ESLINT_PLUGIN='true' VITE_REACT_APP_VERSION=v1.1.234 bun run build` 通过（`5.41s`，总计 `69158.5 kB`，gzip `21517.4 kB`）。

#### 发布与工作流

- 版本：`v1.1.234`（在合并记录提交 `626a28b80` 之后通过 `chore(release): bump version to v1.1.234` 更新 `VERSION` 并保留末尾换行）
- 标签：`v1.1.234`（轻量 tag，打在版本提交 `c0eb50f0f7063ba4f0213d465f84c6d0192a54e0` 上）
- 推送：`main_sunnchao` 分支与 `v1.1.234` tag（`c0eb50f0f`）推送至 `origin`
- 工作流监测（tag 触发）：
  - `Publish Docker image (Multi-arch)` — run `52970649644`（https://github.com/sunnchao/new-api/actions/runs/52970649644）：整体 `success`（总耗时 `8m08s`；`Build & push (amd64) [native]` job `164005511617` `7m37s`、`Build & push (arm64) [native]` job `164005511162` `4m52s`、`Create multi-arch manifests (Docker Hub)` job `164009202824` `0m17s` 均一次性成功）。
    - 独立核验 `ghcr.io/sunnchao/new-api` 与 `docker.io/sunchaowang/new-api` 的 `:v1.1.234` 与 `:latest`，4 个引用均一致：
      - OCI Index digest：`sha256:26d037abef2b5d284567fe10f17efb6b875720a73fae33689239948a98bfeec4`
      - `linux/amd64` manifest digest：`sha256:0fa310d7fa0fe23b63ad1945c425e8c06f7452522abb532cf63b5a8516c6c64d`
      - `linux/arm64` manifest digest：`sha256:c8dff645d1ed23ff176271b7ccd4d3939ad03c482abff78a93a6c45d78be3818`
      - 4 个引用双架构标签均为 `org.opencontainers.image.version=v1.1.234`、`org.opencontainers.image.revision=c0eb50f0f7063ba4f0213d465f84c6d0192a54e0`。
  - `Release (Linux, macOS, Windows)` — run `52970649706`（https://github.com/sunnchao/new-api/actions/runs/52970649706）：部分成功（整体 `failure`，总耗时 `15m01s`）。`Linux Release`（job `164005512200`，`4m46s`，含 amd64 无 AVX 启动校验与 arm64）与 `Windows Release`（job `164005511670`，`6m23s`）均一次性成功并发布至 `v1.1.234` Release（https://github.com/sunnchao/new-api/releases/tag/v1.1.234，发布于 `2026-12-31T13:15:40Z`，含 6 个附件：`new-api-v1.1.234`、`new-api-arm64-v1.1.234`、`new-api-v1.1.234.exe`、`checksums-linux.txt`、`checksums-windows.txt` 与 `THIRD-PARTY-LICENSES.md`）；`macOS Release`（job `164005511911`）因 GitHub 托管 macOS arm64 runner 容量不足未分配到机器（`steps: 0`，`13:11:02Z -> 13:26:02Z`，满 `15m00s` 后 `cancelled`，报错 `The job was not acquired by Runner of type hosted even after multiple attempts`，附注 `Due to capacity constraints, jobs targeting macOS arm64 runners may experience longer queue times.`），待容量恢复后可执行 `gh run rerun 52970649706 -R sunnchao/new-api --failed` 补齐 macOS 产物。
  - `Build Electron App` — run `52970649681`（https://github.com/sunnchao/new-api/actions/runs/52970649681）：整体 `success`（总耗时 `7m48s`；`build (windows-latest)` job `164005511928` `7m30s`，已生成 workflow artifact `windows-build`，ID `18332916744`、`277690959` bytes、`sha256:d1e79f81595a0deb4eb8b24d660d5ce75aa249b8a85f14c606e16433fee10a41`；`release` job `164009122491` `0m14s`，日志显示 `Pattern 'windows-build/*' does not match any files`，产物仅保留在 Actions artifact 中，未出现在 GitHub Release 的 6 个附件列表中，与 `v1.1.230`–`v1.1.233` 既有行为一致）。

### 2027-01-01 — 合并 upstream/main 到 main_sunnchao（版本 v1.1.235）

#### 基本轨迹

- 合并提交：`266fd6aa8`（`266fd6aa852e27d37fcbe6ae23dd1d8b0becabc5`） — `Merge upstream/main into main_sunnchao`
- 合并前本地 HEAD / `origin/main_sunnchao`：`e4ee94877`（`docs: record v1.1.234 workflow results in merge SOP`）
- 上游 HEAD：`276da3bd2`（`276da3bd240f31dd90aad57a8f4e18cbc7b13d68`，`feat(dashboard): show usage trends, rankings and input token cache rates (#8922)`）
- merge-base：`37faadbab`（`37faadbab7d2b6ea75bafe6dea8745b8ca2e112b`）
- 上一次上游同步：`dcfb9031f`（将 `37faadbab` 合入本地 `d9fc27fca`）
- 合并前本地独有提交（自上次上游同步以来，first-parent）：
  - `626a28b80` `docs: record v1.1.234 upstream merge in merge SOP`
  - `c0eb50f0f` `chore(release): bump version to v1.1.234`
  - `e4ee94877` `docs: record v1.1.234 workflow results in merge SOP`
- 上游新增提交：4 个，涉及 214 个文件，`+4933 / -7991`
- 合并提交相对本地第一父提交：209 个文件，`+4915 / -7965`
- 上游最新 Tag / Release：`v1.0.0`（指向 `6c4073c55`，`chore(plugins): bump Alibaba to 1.7.0 and Google to 1.2.1 (#8915)`）

#### 上游提交清单（`37faadbab..276da3bd2`）

- `6c4073c55` chore(plugins): bump Alibaba to 1.7.0 and Google to 1.2.1 (#8915)
- `273d9808c` chore: retire the Electron desktop app (#8916)
- `cd1e97eb9` chore(web): fix lint and formatting in the web app (#8917)
- `276da3bd2` feat(dashboard): show usage trends, rankings and input token cache rates (#8922)

#### 冲突文件与解决方案

| 文件 | 解决方案 |
| --- | --- |
| `.github/workflows/electron-build.yml` | 修改/删除冲突：经主人确认（item 99）跟随上游 `#8916` 下线 Electron 桌面端，删除该工作流（本地仅在 `v1.1.222` 合并中移除过 6 行 `plugin-sync` job，无其他定制），并同步更新本文档第 1、2 节。 |
| `electron/package-lock.json` | 修改/删除冲突：经主人确认跟随上游 `#8916` 删除（本地仅在 `af3609ab2` 产生过 `peer: true` 标记变动，无定制依赖）。 |
| `web/src/components/layout/components/public-navigation.tsx` | 保留本地实现（`key={linkKey}`、推广样式 `PromotionNavContent` / `promotionNavClassName` 与子菜单 `DropdownMenu`）；上游仅将 `key={index}` 改为 `key={link.href}`。 |
| `web/src/components/layout/components/top-nav.tsx` | 保留本地实现（已采用 `import type { TopNavLink }`，并包含推广导航与子菜单渲染）；上游仅调整 type-only import 与自闭合标签。 |
| `web/src/features/dashboard/components/models/log-stat-cards.tsx` | 采用上游 `#8922` 重构版本；本地相对 merge-base 仅误增一行重复 `import { toIntlLocale } from '@/i18n/languages'`。 |
| `web/src/features/subscriptions/constants.ts` | 保留本地实现（已采用 `import type { TFunction }`，并包含 `SUBSCRIPTION_STATUS_LABEL_KEYS`、`ADMIN_SUBSCRIPTION_STATUS_FILTERS`、`BILLING_MODES` 与 `RESET_MODES`）。 |

#### 合并复核与本地修复说明

- 本次合并涉及计费/消费日志分析字段（`service/quota.go`、`service/text_quota.go`、`model/log.go`）、`quota_data` 新增列（`input_tokens`、`cache_rate_read_tokens`）、任务插件版本号（`alibaba` `1.7.0`、`google` `1.2.1`）以及大量前端仪表盘/i18n/安装向导变更，已按门禁完整查阅 `.agents/rules/billing.md`、`pluginkit/v1.md`、`web/AGENTS.md` 与 `.agents/skills/{i18n-translate,shadcn-ui,vercel-react-best-practices}/SKILL.md`。
- **Electron 下线（`#8916`）核查**：经主人决策跟随上游删除 `electron/` 全部 12 个已跟踪文件与 `.github/workflows/electron-build.yml`，合入 `web/src/features/setup/components/database-step.tsx` 移除桌面桥接与 2 条桌面提示 i18n 键（磁盘上原有的 `electron/node_modules` 仍由 `.gitignore:45:node_modules` 忽略，无未跟踪文件）。
- **自有定制保留核查**：
  - `model/topup.go` 中 6 处 `GrantTopupCampaignBonus` 充值加赠钩子完整保留（第 `313`、`378`、`611`、`680`、`737`、`796` 行）。
  - `CompleteSubscriptionOrder` 全部活跃调用方（`controller/subscription_payment_epay.go`、`controller/topup_creem.go`、`controller/topup_stripe.go`、`controller/topup_waffo_pancake.go`）第 5 参数 `c.ClientIP()` / `callerIp` 完整保留。
  - `model/log.go` 中本地 `RequestIp` 与 `service/quota.go` / `service/text_quota.go` 本地参数完整保留，仅新增分析专用字段 `PromptExcludesCache` 与 `AnalyticsCacheReadTokens`。
  - `.gitignore`、`AGENTS.md`、`web/src/routes/_authenticated/chat/$chatId.tsx`、`web/src/features/pricing/components/model-details.tsx`、`web/src/features/rankings/index.tsx` 与 `web/vitest.config.ts` 自动合并均无语义回退。
- **合并后测试夹具修复**：`model/usedata_flow_test.go` 中上游新增的 `TestDashboardInputTokens` 调用 `gin.CreateTestContext(httptest.NewRecorder())` 时未设置 `ctx.Request`，在本地 `model/log.go:435` 执行 `RequestIp: c.ClientIP()` 时发生 nil 指针 panic；已为该子测试补充 `ctx.Request = httptest.NewRequest("POST", "/v1/chat/completions", nil)`，未改动生产逻辑。
- **前端自动格式化保护**：验证过程中 `oxfmt --write` 曾将 `web/src/routes/_authenticated/chat/$chatId.tsx` 的导入移至版权头上方并重排 `model-details.tsx` 未改动行，已通过 `git checkout --` 恢复为自动合并原状。
- **插件版本（`#8915`）**：`plugins/tasks/alibaba/plugin.js` 升至 `1.7.0`，`plugins/tasks/google/plugin.js` 升至 `1.2.1`。
- **i18n**：7 份 `web/src/i18n/locales/*.json` 均保持同步（各 `8120` 键，相对 `v1.1.234` 的 `8102` 键为上游 `#8922` `+20` 与 `#8916` `-2`）；已还原 `bun run i18n:sync` 生成的 `_reports/` 变更并清理 `_sync-report.json`。
- 全量变更清单可用 `git diff --name-status e4ee94877 266fd6aa8` 追溯。

#### 验证结果

- 格式与空白：`gofmt -l`（全部变更 `.go` 文件及修复后的 `model/usedata_flow_test.go`）与 `git diff --cached --check` 均通过，全仓无冲突标记、无未跟踪文件；`common/log_text.zh-CN.json` JSON 解析通过；`pluginkit/`、`relaykit/`、`tokenkit/` 本次无变更。
- 根模块编译与测试（Go `1.26.12`，前端构建先行完成，无 `web/dist` 竞态）：
  - `go build ./... && go test ./... -run '^$' -count=1`：全部包编译通过。
  - `go test ./pkg/perf_metrics ./plugins ./service -count=1`：`PASS`（`pkg/perf_metrics` `0.654s`、`plugins` `1.421s`、`service` `1.423s`；含 `TestPerformanceAggregationAndFlush` TTFT 加权与实时/音频缓存统计回归）。
  - `go test ./model -run 'TestGetFlowQuotaData|TestDashboard|TestLogQuotaData|TestPerfMetric|Test.*TopUp|Test.*Topup|Test.*Campaign|Test.*Subscription' -count=1`：修复 `TestDashboardInputTokens` 请求夹具后 `PASS`（`1.112s`）。
  - `go test . -count=1`：`PASS`（`0.846s`）。
- 真实三库验证（针对 `model/usedata.go` `QuotaData` 新增 `input_tokens` 与 `cache_rate_read_tokens` 列；使用临时 OrbStack 容器 `mysql:8.4` 与 `postgres:18-alpine`，测毕已自动删除且 `docker ps -a` 无残留）：
  - `TestGetFlowQuotaDataUsesQuotaDataRoleSpecificDimensions`：`PASS`（`1.13s`；`sqlite` `0.00s`、`mysql` `8.4.13` `0.78s`、`postgres` `18.7` `0.34s`）。
  - 从 `v1.1.234` `quota_data` 结构升级 + 新库双次 `AutoMigrate` 幂等性 + 保留既有行与复合索引 + 增量更新/查询（使用 `github.com/glebarez/sqlite`、`gorm.io/driver/mysql`、`gorm.io/driver/postgres`）：
    - SQLite `3.50.4`：`DB_UPGRADE_OK count=2 quota=600 token_used=380 cache_read=230 input=100 cache_rate_read=40`。
    - MySQL `8.4.13`：`DB_UPGRADE_OK count=2 quota=600 token_used=380 cache_read=230 input=100 cache_rate_read=40`。
    - PostgreSQL `18.7`：`DB_UPGRADE_OK count=2 quota=600 token_used=380 cache_read=230 input=100 cache_rate_read=40`。
- 前端校验与构建：
  - `bun run i18n:sync`：7 语种均为 `8120` 键，`missingCount: 0`、`extrasCount: 0`，未翻译计数维持基线（`ja: 5`、`ru: 7`、`zh: 3`，其余为 `0`）。
  - `oxfmt --check` / `oxlint`（4 个冲突解决文件）：0 format issues，0 warnings，0 errors。
  - 全部 163 个变更 TS/TSX 文件：`oxfmt --check` 仅 `model-details.tsx` 与 `chat/$chatId.tsx` 有上游/基线格式差异（已保留自动合并原状未做无关重排）；`oxlint --quiet` 报告 `1 warning` 与 `8 errors`（均属 `HEAD`/上游未修改行既有基线：`amount-discount-dialog.tsx:86`、`redemptions-columns.tsx:35-36` 两条、`task-logs-filter-bar.tsx:102`、`dashboard-section.tsx:97`、`flow-charts.tsx:277`、`web-preview.tsx:170`、`chat/$chatId.tsx:102`）。
  - `bun check -b`：`101` 条既有错误（40 个文件），较 `v1.1.229`–`v1.1.234` 基线（`103` 条）减少 2 条。
  - Vitest（25 个受影响测试套）：`23/25` 文件、`219/221` 用例通过（含 `|forks| charts.test.ts` `29/29`、`database-step.test.tsx` `1/1`、`summary-cards.test.tsx` `2/2`、`common-logs-stats.test.tsx` `2/2`、`summary.test.tsx` `10/10`、`time-filter.test.tsx` `1/1`、`time-range.test.ts` `2/2`、`usage.test.tsx` `7/7`、`flow-tooltip.test.ts` `2/2`、`task-price-display.test.tsx` `35/35`、`cost-display.test.tsx` `16/16`、`settings.test.tsx` `17/17`、`setup-guide.test.tsx` `6/6`、`server-error-notifications.test.ts` `21/21`、`flow.test.ts` `27/27`）。2 处失败均属既有基线：`model-analytics.test.tsx`（`7/8` 通过，1 例触发既有 `TypeError: getPageNumbers is not a function`）与 `group-settings.test.tsx`（`10/11` 通过，单独复跑仍为既有 `Expected 'Updated description', Received 'U'`）。
  - 生产构建：`cd web && DISABLE_ESLINT_PLUGIN='true' VITE_REACT_APP_VERSION=v1.1.235 bun run build` 通过（`5.02s`，总计 `69174.9 kB`，gzip `21523.5 kB`）。

#### 发布与工作流

- 版本：`v1.1.235`（在合并记录提交 `6c16eaaf1` 之后通过 `chore(release): bump version to v1.1.235` 更新 `VERSION` 并保留末尾换行）
- 标签：`v1.1.235`（轻量 tag，打在版本提交 `f7a5830fedc6f8823621f60a02c655b69dd6c920` 上）
- 推送：`main_sunnchao` 分支与 `v1.1.235` tag（`f7a5830fe`）推送至 `origin`
- 工作流监测（tag 触发；`Build Electron App` 已随 `#8916` 下线，不再触发）：
  - `Publish Docker image (Multi-arch)` — run `53048532577`（https://github.com/sunnchao/new-api/actions/runs/53048532577）：整体 `success`（`22:28:25Z -> 22:34:57Z`，总耗时 `6m32s`；`Build & push (amd64) [native]` job `164264982564` `5m26s`、`Build & push (arm64) [native]` job `164264982268` `6m07s`、`Create multi-arch manifests (Docker Hub)` job `164267391671` `0m19s` 均一次性成功）。
    - 独立核验 `ghcr.io/sunnchao/new-api` 与 `docker.io/sunchaowang/new-api` 的 `:v1.1.235` 与 `:latest`，4 个引用均一致：
      - OCI Index digest：`sha256:555d790ceeb2aaf7c0b441b93a0bce7c93ac0e79d26f5327a6a564138ce82749`
      - `linux/amd64` manifest digest：`sha256:d9bfa2d77d2666854664ce153c71d3ac2374f5aecd5cb3b1ff0bd43f796209b0`
      - `linux/arm64` manifest digest：`sha256:d285bf9b13c7614448217700090b80a46d124f4f9be41c7515e3864fb223336e`
      - 双架构标签均为 `org.opencontainers.image.version=v1.1.235`、`org.opencontainers.image.revision=f7a5830fedc6f8823621f60a02c655b69dd6c920`。
  - `Release (Linux, macOS, Windows)` — run `53048532595`（https://github.com/sunnchao/new-api/actions/runs/53048532595）：整体 `success`（`22:28:25Z -> 22:35:59Z`，总耗时 `7m34s`；`macOS Release` job `164264982389` `5m05s`、`Linux Release` job `164264982682` `5m41s`（含 amd64 无 AVX 启动校验与 arm64）、`Windows Release` job `164264982702` `7m31s` 均一次性成功）。
    - Release 页面：https://github.com/sunnchao/new-api/releases/tag/v1.1.235（发布于 `2026-12-31T22:32:56Z`，全部 8 个附件均已上传：`new-api-v1.1.235`、`new-api-arm64-v1.1.235`、`new-api-macos-v1.1.235`、`new-api-v1.1.235.exe`、`checksums-linux.txt`、`checksums-macos.txt`、`checksums-windows.txt` 与 `THIRD-PARTY-LICENSES.md`）。

### 2027-01-01 — 合并 upstream/main 到 main_sunnchao（版本 v1.1.236）

#### 基本轨迹

- 合并提交：`8ec8e04bc`（`8ec8e04bcc5bb2cd84b1bbfdfccd254425984249`） — `Merge upstream/main into main_sunnchao`
- 合并前本地 HEAD：`bd8f1cbab`（`bd8f1cbabff19a5d4b3224c1036b246e9a6f027b`，`feat(usage-logs): show client name in usage logs`，领先 `origin/main_sunnchao` `a07ae10af` 1 个提交）
- 上游 HEAD：`ed47b314c`（`ed47b314c0779298515cd3c9d75488eb5526432b`，`fix(payment): add optional Epay RSA create-response verify skip and pre-save probe (#8933)`；较任务检测基线 `6db16c763` 新增 `#8933`）
- merge-base：`276da3bd2`（`276da3bd240f31dd90aad57a8f4e18cbc7b13d68`）
- 上一次上游同步：`266fd6aa8`（将 `276da3bd2` 合入本地 `e4ee94877`）
- 合并前本地独有提交（自上次上游同步以来，first-parent）：
  - `6c16eaaf1` `docs: record v1.1.235 upstream merge in merge SOP`
  - `f7a5830fe` `chore(release): bump version to v1.1.235`
  - `a07ae10af` `docs: record v1.1.235 workflow results in merge SOP`
  - `bd8f1cbab` `feat(usage-logs): show client name in usage logs`
- 上游新增提交：3 个，涉及 132 个文件，`+3192 / -1407`
- 合并提交相对本地第一父提交：132 个文件，`+3192 / -1407`
- 上游最新 Tag / Release：仍为 `v1.0.0`（无新 Tag / Release）

#### 上游提交清单（`276da3bd2..ed47b314c`）

- `9589b176b` fix(channels): improve channel cards, priority dragging and action dialogs (#8931)
- `6db16c763` fix(web): apply the selected corner radius across the console (#8930)
- `ed47b314c` fix(payment): add optional Epay RSA create-response verify skip and pre-save probe (#8933)

#### 冲突文件与解决方案

- 本次合并无内容冲突（0 个冲突文件）。
- 全部 28 个重叠文件均自动合并通过，逐一复核确认本地定制与上游新增完整共存：
  - 后端（3 个重叠文件）：
    - `controller/subscription_payment_epay.go`：保留 `CompleteSubscriptionOrder` 第 5 参数 `c.ClientIP()` 及续费/失败保护，合入 `startEpayPurchase` 新参数 `operation_setting.GetPaymentSetting().EpaySkipCreateResponseVerify`。
    - `middleware/access_token_routes.go`：保留本地自定义访问令牌规则，合入 `"POST /api/option/epay/probe": accessTokenScopeRule("option:write")`。
    - `router/api-router.go`：保留本地路由与 Waffo Pancake 管理端点，合入 root 路由 `optionRoute.POST("/epay/probe", controller.ProbeEpaySettings)`。
  - 其余后端新增变更（2 个无重叠文件）：`controller/topup.go`（`startEpayPurchase` 可选跳过下单响应验签、区分缺签名与验签失败、新增 `ProbeEpaySettings` 无落盘探测接口，使用 `common.DecodeJson`/`common.Unmarshal`/`common.JoinBaseURLAndRequestPath`）与 `setting/operation_setting/payment_setting.go`（新增 `EpaySkipCreateResponseVerify` 默认 `false`）。
  - 前端（25 个重叠文件）：
    - `web/src/features/usage-logs/components/columns/common-logs-columns.tsx`、`common-log-mobile-card.tsx`、`log-cost-display.tsx`、`cost-display.test.tsx`：完整保留本地 `client_name` 客户端名称列与移动卡片字段，仅合入上游圆角令牌与 `Button` 调整。
    - `web/src/features/system-settings/{billing/index.tsx,billing/section-registry.tsx,integrations/payment-settings-section.tsx,models/group-ratio-form.tsx,types.ts}`：完整保留本地 `InvoiceAllowSubscriptionRecordsEnabled`、`WaffoPancakeUnitPrice`、`WaffoPancakeMinTopUp`、`topup_campaign_setting.*` 等定制，合入上游 `payment_setting.epay_skip_create_response_verify` 开关及 Epay RSA 保存前探测拦截（配置 Epay RSA 时需通过「探测支付链接」后才启用「保存全部设置」）。
    - `web/src/features/channels/index.tsx`、`web/src/components/{group-badge.tsx,layout/components/mobile-drawer.tsx,layout/components/public-header.tsx}`、`web/src/features/{auth/auth-layout.tsx,home/components/sections/hero.tsx,home/components/sections/how-it-works.tsx,system-info/components/system-instances-panel.tsx}`、`web/src/styles/theme.css`：完整保留本地推广导航（`PromotionNavContent`）等定制，合入上游渠道卡片视图（`wrapActions={viewMode === 'card'}`）及全局圆角比例体系（`--radius-auto`）。
    - `web/src/i18n/locales/{en,fr,ja,ru,vi,zh,zh-TW}.json`（7 个）：无冲突自动合并，各语种均由 `8120` 键增至 `8145` 键（`+25`）。

#### 合并复核说明

- 已按门禁查阅 `.agents/rules/billing.md`、`web/AGENTS.md` 以及 `.agents/skills/{i18n-translate,shadcn-ui,vercel-react-best-practices}/SKILL.md`；本次合并无 `model/`、GORM 模型、数据库迁移、`pluginkit/`、`relaykit/`、`tokenkit/` 或 `common/quota_math.go` 变更，不涉及三数据库 schema 变更与独立子模块构建。
- **自有定制保留核查**：
  - `model/topup.go` 6 处 `GrantTopupCampaignBonus` 钩子完整保留（第 `313`、`378`、`611`、`680`、`737`、`796` 行）。
  - `target_tier_index` 与手动调档审计兼容逻辑完整保留（`controller/topup_campaign.go`、`model/audit_other.go`、`web/src/features/usage-logs/audit/`）。
  - `CompleteSubscriptionOrder` 全部活跃调用方第 5 参数 `c.ClientIP()` / `callerIp` 完整保留（`controller/subscription_payment_epay.go`、`topup_creem.go`、`topup_stripe.go`、`topup_waffo_pancake.go`）。
  - `RequestIp` 与 `client_name` 客户端名称列完整保留（`model/log.go`、`service/log_client.go`、`controller/log.go`、`web/src/features/usage-logs/`）。
  - Chirou/Sub2API OAuth 与额度迁移（`SUB2API_SSO_ENABLED`、`SyncTopicSub2APIOAuth`、`ReloadSub2APIOAuthCache`）与推广导航（`PromotionNavContent`）完整保留。
  - Electron 桌面端保持下线状态（`electron/` 与 `.github/workflows/electron-build.yml` 均无已跟踪文件）。
- 全量变更清单可用 `git diff --name-status bd8f1cbab 8ec8e04bc` 追溯。

#### 验证结果

- 格式、空白与冲突标记：`gofmt -l`（5 个变更 `.go` 文件）、`git diff --cached --check` 均通过，全仓无冲突标记；`common/log_text.zh-CN.json` JSON 解析通过。
- Go 编译与定向测试（Go `1.26.12`，前端构建先行完成，无 `web/dist` 竞态）：
  - `go build ./... && go test ./... -run '^$' -count=1`：全部包编译通过。
  - `go test ./setting/operation_setting ./middleware ./router . -count=1`：全部通过（`operation_setting` `0.343s`、`middleware` `2.602s`、`router` `10.336s`、根包 `1.002s`）。
  - `go test ./controller -run 'TestEpay|TestPayment|TestTopUp|TestTopup|TestSubscription|TestStripe|TestWaffo|TestPancake|TestLog' -skip 'TestRelayKeepAlive' -count=1`：`PASS`（`5.575s`，跳过既有 `TestRelayKeepAlive*` nil-Redis panic 基线）。
  - `go test ./controller -run 'Test.*Export|Test.*Client|TestEpayRSAMode' -count=1 -v`：`PASS`（`1.770s`）；`go test ./model -run 'Test.*Log|Test.*TopUp|Test.*Topup|Test.*Campaign|Test.*Subscription' -count=1`：`PASS`（`0.853s`）。
- 前端校验与构建：
  - `cd web && bun run i18n:sync`：7 语种均为 `8145` 键，`missingCount: 0`、`extrasCount: 0`，25 个上游新增键在 7 语种中存在性与 `{{variable}}` 占位符一致（`0` 误差）；未翻译计数维持基线（`ja: 5`、`ru: 7`、`zh: 3`，其余为 `0`）。校验后已还原 `web/src/i18n/locales/_reports/` 并删除 `_sync-report.json`。
  - `oxfmt -c .oxfmtrc.json --check`（117 个变更 TS/TSX 文件）：仅 4 个上游/基线文件存在格式差异（`auth-layout.tsx`、`how-it-works.tsx`、`system-instances-panel.tsx`、`payment-settings-section.tsx`），未做无关重排。
  - `oxlint -c .oxlintrc.json --quiet`（111 个匹配文件）：报告 `11 warnings`、`18 errors`（均为上游/基线文件中的 React Compiler 规则告警，包括 `channel-provider-picker.tsx:183`、`telegram-bind-dialog.tsx:85`、`settings-page-context.tsx:152`、`channel-selector-dialog.tsx:90`、`payment-settings-section.tsx:1186`、`edit-tag-dialog.tsx:98`、`channel-status.tsx:57/59/64`、`request-plugin-try-panel.tsx:564`、`channels-table.tsx:337/525`、`use-channel-priority-drag.ts:231/504/628`、`floating-window.tsx:227`、`activity-time-cell.tsx:59`、`password-strength.tsx:203`）。
  - `bun check -b`：`101` 条既有错误（40 个文件），与 `v1.1.235` 基线完全一致；变更文件中出现的错误均属既有未使用符号（`hero.tsx:59`、`payment-settings-section.tsx:488/566/614/686`、`common-logs-columns.tsx:27/53/64/67`）。
  - Vitest（22 个受影响测试套）：`19/22` 文件、`217/255` 用例通过（含 `theme-radius.test.tsx`、`priority-order.test.tsx`、`priority-guide.test.tsx`、`table-refresh.test.tsx`、`dialog-states.test.tsx`、`multi-key-manage-dialog.test.tsx`、`status-code-risk-dialog.test.tsx`、`floating-window.test.tsx`、`section-page-layout.test.tsx`、`layout.test.ts`、`telegram-login-dialog.test.tsx`、`api-key-group-cell.test.tsx`、`api-key-group-combobox.test.tsx`、`cost-display.test.tsx`、`mobile-card.test.tsx`、`detail-preview.test.tsx`、`channel-quick-options.test.tsx`、`channels-columns-status-tooltip-content.test.tsx`、`theme-color.test.tsx`）；其余 3 个文件共 `38` 项失败均属已知基线 `TypeError: getPageNumbers is not a function`（`channel-test-dialog-endpoints.test.tsx` `7` 例、`pricing-sync.test.tsx` `16` 例、`model-ratio-table-selection.test.tsx` `15` 例，`DataTablePagination` 受 `web/src/lib/utils.js` 遮蔽导出影响）。
  - 生产构建：`cd web && DISABLE_ESLINT_PLUGIN='true' bun run build` 通过（`8.63s`，总计 `69208.5 kB`，gzip `21533.6 kB`）。

#### 发布与工作流

- 版本：`v1.1.236`（在合并记录提交 `70ddb3593` 之后通过 `chore(release): bump version to v1.1.236` 更新 `VERSION` 并保留末尾换行）
- 标签：`v1.1.236`（轻量 tag，打在版本提交 `3ac30eea3fd3e6de8617976896cf84e1c62b09ef` 上）
- 推送：`main_sunnchao` 分支与 `v1.1.236` tag（`3ac30eea3`）推送至 `origin`
- 工作流监测（tag 触发；`Build Electron App` 已随 `#8916` 下线，不再触发）：
  - `Publish Docker image (Multi-arch)` — run `53118912350`（https://github.com/sunnchao/new-api/actions/runs/53118912350）：整体 `success`（`09:24:03Z -> 09:30:19Z`，总耗时 `6m16s`；`Build & push (amd64) [native]` job `164489475948` `5m35s`、`Build & push (arm64) [native]` job `164489476014` `5m55s`、`Create multi-arch manifests (Docker Hub)` job `164491456168` `0m13s` 均一次性成功）。
    - 独立核验 `ghcr.io/sunnchao/new-api` 与 `docker.io/sunchaowang/new-api` 的 `:v1.1.236` 与 `:latest`，4 个引用均一致：
      - OCI Index digest：`sha256:ad957a2fbe65f42e56227194af6ade35c7a6c2eb6d59095d47407950086f391e`
      - `linux/amd64` manifest digest：`sha256:59bc98f2436a1c831ff5deacebf4698620cf7ac70aee6c9a9ec0a612c1338722`
      - `linux/arm64` manifest digest：`sha256:c47054efa7d32a4a6b371e00a4a387b4995603795f62469100fb8150a0090a75`
      - 两个仓库双架构标签均为 `org.opencontainers.image.version=v1.1.236`、`org.opencontainers.image.revision=3ac30eea3fd3e6de8617976896cf84e1c62b09ef`。
  - `Release (Linux, macOS, Windows)` — run `53118912340`（https://github.com/sunnchao/new-api/actions/runs/53118912340）：整体 `success`（`09:24:03Z -> 09:31:50Z`，总耗时 `7m47s`；`Linux Release` job `164489476050` `6m01s`（含 amd64 无 AVX 启动校验与 arm64）、`Windows Release` job `164489475801` `6m45s`、`macOS Release` job `164489476071` `2m44s` 均一次性成功）。
    - Release 页面：https://github.com/sunnchao/new-api/releases/tag/v1.1.236（发布于 `2027-01-01T09:29:35Z`，全部 8 个附件均已上传）：
      - `new-api-v1.1.236`（`156106914` bytes，`sha256:e9c7dab35d256adc80ca439a78531704f220a82b23672a77be1f47a8f496eda5`）
      - `new-api-arm64-v1.1.236`（`150405385` bytes，`sha256:e12108fae6a99af3cbb876bd8c40798e338fc5813a44c65ddee4a0dc7a15308f`）
      - `new-api-macos-v1.1.236`（`186105282` bytes，`sha256:7065ca97c4bd9b95c720bbaa954a3c00795458c686fcdda2c854c53e2e3d772c`）
      - `new-api-v1.1.236.exe`（`158144000` bytes，`sha256:ee2606d835e30bf2f5c25dad548ca8b99cc2feaf013807ee49c3f819f9f6035d`）
      - `checksums-linux.txt`（`172` bytes，`sha256:b7a17c7fd2fa34bd75610460b4f14b591a9a52a9f3ed3ac0b9c1bf74ff53ccba`）
      - `checksums-macos.txt`（`89` bytes，`sha256:c1672b94536392ab0b4308bf6d8b57d26ea8b96071160289c29f9efc06666f34`）
      - `checksums-windows.txt`（`87` bytes，`sha256:cda6350c39be45a2fe87ba41ea0b0eb56cc6e32e5819252aed9b6432176d21c3`）
      - `THIRD-PARTY-LICENSES.md`（`53840` bytes，`sha256:1ae615716438d89fd69e57e8cb54d20e7d0a00e2372e8a6a1f538359aadea548`）

### 2027-01-02 — 合并 upstream/main 到 main_sunnchao（版本 v1.1.237）

#### 基本轨迹

- 合并提交：`8873bc0cd`（`8873bc0cdbfa9cf54c138cb0f721eea6112ec697`） — `Merge upstream/main into main_sunnchao`
- 合并前本地 HEAD / `origin/main_sunnchao`：`ad784ec00`（`ad784ec00b83ddeb02d1e1247cd8a14e68663e5d`，`docs: record v1.1.236 workflow results in merge SOP`）
- 上游 HEAD：`37108f3bf`（`37108f3bf7d87d974bae379dd9d5acb5b0038022`，`fix(perf_metrics): exclude request plugin rejections from model performance metrics (#8955)`）
- merge-base：`ed47b314c`（`ed47b314c0779298515cd3c9d75488eb5526432b`）
- 上一次上游同步：`8ec8e04bc`（将 `ed47b314c` 合入本地 `bd8f1cbab`）
- 合并前本地独有提交（自上次上游同步以来，first-parent）：
  - `70ddb3593` `docs: record v1.1.236 upstream merge in merge SOP`
  - `3ac30eea3` `chore(release): bump version to v1.1.236`
  - `ad784ec00` `docs: record v1.1.236 workflow results in merge SOP`
- 上游新增提交：3 个，涉及 15 个文件，`+380 / -177`
- 合并提交相对本地第一父提交：15 个文件，`+403 / -206`
- 上游最新 Tag / Release：仍为 `v1.0.0`（无新 Tag / Release）

#### 上游提交清单（`ed47b314c..37108f3bf`）

- `8e36c7439` fix(billing): charge subscription overruns in full at settlement (#8921)
- `a5fc85fc8` fix(relaykit): use low as the minimum thinking level for gemini-3.8-flash (#8950)
- `37108f3bf` fix(perf_metrics): exclude request plugin rejections from model performance metrics (#8955)

#### 冲突文件与解决方案

| 文件 | 解决方案 |
| --- | --- |
| `model/subscription.go` | `PreConsumeUserSubscription` 改用上游 `sub.canReserve(consumeAmount)`（传按计费模式计算后的 `consumeAmount` 而非原始 `amount`，兼容按次订阅 `consumeAmount = 1`），保留本地 `logSubscriptionCandidateDebug`、`insufficientErr`（超支时 `remain` 夹紧至 `>= 0`）与小时/日/周/月 4 项周期限额校验；采用上游 `SubscriptionQuotaChange`、`adjustSubscriptionQuota` 与 `applySubscriptionDeltaTx`（结算阶段不再将正差额截断于 `AmountTotal`，仅防 `int64` 溢出并记 `SysError`），同时在 `applySubscriptionDeltaTx` 中保留 4 项周期限额计数器按 `applied` 同步更新（夹紧于 `[0, math.MaxInt64]`），并完整保留本地 `AdminUserSubscriptionOverview` 与 `AdminListAllUserSubscriptions`。 |
| `service/billing_session.go` | `Settle` 采用上游 `recordSubscriptionChange(s.relayInfo, sub.settlement)`，同时保留本地 `sub.BillingMode != model.SubscriptionBillingModeRequest` 守卫（避免按次订阅的零值 `sub.settlement` 覆盖 `syncRelayInfo()` 写入的订阅总量与已用数，并保持 `SubscriptionPostDelta == 0`）。 |
| `service/funding_source.go` | `SubscriptionFunding` 同时保留上游 `AmountUsedBefore` / `settlement model.SubscriptionQuotaChange` 与本地 `BillingMode` / `requireExplicitGroup` / `subscriptionOnly`；`Settle` 保留 `delta == 0` 清零与按次订阅仅调 `model.SettleTokenQuota(delta, token)` 分支，其余走上游 `model.SettleSubscriptionQuota` 并记录 `s.settlement`。 |
| `service/log_info_generate.go` | `appendBillingInfo` 保留本地 `subscription_billing_mode` 输出，采用上游 `appendSubscriptionCharge`（`subscription_remain` 现按 `AmountTotal - AmountUsed` 记录，超支时可为负值，无会话兼容路径与异步任务差额/退款日志均统一记录订阅消耗）及 `else if relayInfo.BillingSource != ""`。 |
| `service/subscription_settle_test.go` | 合入上游新增导入并移除本地 `newBillingTestContext` 已有定义下未使用的 `net/http/httptest` 与 `github.com/gin-gonic/gin`；上游新增 `TestSubscriptionRefundWhileOverdrawn` 的 `model.PreConsumeUserSubscription` 调用补齐本地第 6 参数 `""`（分组参数）。 |
| `service/task_billing.go` | `taskAdjustFunding` 保留本地按次订阅分支（`delta < 0` 退 1 次，`delta >= 0` 不调订阅用量），配额模式任务采用上游 `model.SettleSubscriptionQuota` 并在 `other` 上调用 `appendSubscriptionCharge`。 |

#### 合并复核说明

- 已按强制门禁通读 `.agents/rules/billing.md`；本次合并无前端文件、`web/src/i18n/locales/*.json`、`pluginkit/`、`tokenkit/`、GORM schema 或数据库迁移变更，仅改动 Go 代码与 `common/log_text.zh-CN.json`。
- 复核其余 3 个自动合并重叠文件（`relay/common/relay_info.go`、`service/quota.go`、`service/text_quota_test.go`）及 6 个干净合入文件（`common/log_text.zh-CN.json`、`pkg/perf_metrics/metrics_test.go`、`pkg/perf_metrics/outcome.go`、`relaykit/relayconvert/reasoning/gemini.go`、`relaykit/relayconvert/reasoning/gemini_test.go`、`service/billing.go`），确认无语义冲突：
  - `relay/common/relay_info.go`：保留 `SubscriptionBillingMode`，`SubscriptionAmountUsedAfterPreConsume` 替换为 `SubscriptionAmountUsedBefore` 与 `SubscriptionAmountUsed`。
  - `service/billing.go`：无 `BillingSession` 兼容路径的订阅请求改走 `model.SettleSubscriptionQuota` 并调用 `recordSubscriptionChange`。
  - `service/quota.go`：`PostConsumeQuota` 改接 `SubscriptionQuotaChange` 并在 `quota != 0` 时调用 `recordSubscriptionChange`；`checkAndSendSubscriptionQuotaNotify` 改用 `SubscriptionAmountUsedBefore` / `SubscriptionAmountUsed`。
  - `service/text_quota_test.go`：SQLite DSN 增补 `&_txlock=immediate`，并将 `testConcurrentSubscriptionSettlement` 纳入 `TestFixedPriceBillingDatabaseMatrix`，断言更新为按实扣减超支额度。
  - `common/log_text.zh-CN.json`：`"subscription %d exhausted at settlement, %d quota of the final delta uncovered"` 替换为 `"subscription %d usage reached the int64 limit, %d quota could not be recorded"`（配合 `SysError`）。
  - `pkg/perf_metrics/` 与 `relaykit/relayconvert/reasoning/`：干净合入 `#8955`（本地请求插件拒绝 `ErrorCodeRequestRejected` 计入 `OutcomeIgnored`，上游同名错误与插件故障仍计 `OutcomeFailure`）与 `#8950`（`gemini-3.8-flash` 最低思考级别为 `low`）。
- **行为变化提醒**：
  - 结算阶段发生订阅超支时，超支额现全额计入 `user_subscriptions.amount_used` 及本地小时/日/周/月周期计数器，不再截断至 `amount_total`；使用日志 `other.subscription_remain` 可为负值（管理端总览接口 `AdminListAllUserSubscriptions` 仍保持 `AmountRemaining >= 0` 的既有契约）。
- **自有定制保留核查**：
  - `model/topup.go` 6 处 `GrantTopupCampaignBonus` 钩子完整保留（第 `313`、`378`、`611`、`680`、`737`、`796` 行）。
  - `target_tier_index` 与手动调档审计兼容逻辑完整保留（`controller/topup_campaign.go`、`model/audit_other.go`、`web/src/features/usage-logs/audit/`）。
  - `CompleteSubscriptionOrder` 全部活跃调用方第 5 参数 `c.ClientIP()` / `callerIp` 完整保留（`controller/subscription_payment_epay.go`、`topup_creem.go`、`topup_stripe.go`、`topup_waffo_pancake.go`）。
  - `RequestIp` 与 `client_name` 客户端名称列完整保留（`model/log.go`、`controller/log.go`、`controller/log_export_test.go`、`web/src/features/usage-logs/`）。
  - Chirou/Sub2API OAuth 与额度迁移（`SUB2API_SSO_ENABLED`、`SyncTopicSub2APIOAuth`、`ReloadSub2APIOAuthCache`）与推广导航（`PromotionNavContent`）完整保留。
  - Electron 桌面端保持下线状态（`electron/` 与 `.github/workflows/electron-build.yml` 均无已跟踪文件）。
- 全量变更清单可用 `git diff --name-status ad784ec00 8873bc0cd` 追溯。

#### 验证结果

- 格式、空白与冲突标记：`gofmt -l`（全部变更 `.go` 文件）、`git diff --cached --check` 均通过，全仓无冲突标记；`common/log_text.zh-CN.json` JSON 解析通过（`880` 键）。
- 独立子模块：`cd relaykit && GOWORK=off go build ./... && GOWORK=off go test ./... -count=1` 全部通过（含 `relaykit/relayconvert/reasoning` `0.449s`）；`pluginkit/` 与 `tokenkit/` 本次无变更。
- 根模块编译与测试（`go version go1.26.12 darwin/arm64`；本次无前端改动）：
  - `go build ./... && go test ./... -run '^$' -count=1`：全部包编译通过。
  - `go test ./service ./pkg/perf_metrics ./relay/common ./model -count=1`：全部通过（`service` `16.037s`、`pkg/perf_metrics` `0.603s`、`relay/common` `0.405s`、`model` `8.897s`）。
  - `go test ./common -count=1`：通过（`1.221s`）。
  - `go test ./controller -run 'Test.*Subscription|Test.*Log|Test.*TopUp|Test.*Topup' -skip 'TestRelayKeepAlive' -count=1`：通过（`11.906s`，跳过既有 `TestRelayKeepAlive*` nil-Redis panic 基线）。
  - `go test . -count=1`：通过（`0.839s`）。
  - 关键定向用例（均 `PASS`）：`TestSettleUserSubscriptionDelta`、`TestSubscriptionRefundWhileOverdrawn`、`TestBillingSessionSubscriptionSettleOverrunSwitchesPlanAndRejects`、`TestSubscriptionOverrunRejectedDuringRealtimeButChargedAtSettlement`、`TestRecalculateTaskQuota_SubscriptionOverrunChargesFullDelta`、`TestBillingSessionRequestSubscriptionSettlesTokenOnly`、`TestFixedPriceBillingDatabaseMatrix/sqlite`（含 `settlement` 与 `concurrent_subscription_settlement`）。
- **数据库联调说明（未完成真机 MySQL / PostgreSQL 实测）**：本次变更无 schema / 迁移 / 原生 SQL 修改（继续复用 `lockForUpdate(tx)` 与 GORM `First` / `Save`），SQLite `3.50.4` 下全量 `model` 与 `service` 测试通过；因本机 OrbStack 数据盘 `/Volumes/T7 Mac/工作/docker` 当前未挂载，且无本地 `mysqld` / `postgres` 可执行文件，`TestFixedPriceBillingDatabaseMatrix/mysql` 与 `postgres` 子测试已跳过，未能执行真实 MySQL / PostgreSQL 并发联调，故不声明已完成真机三库验证。
- 前端与 i18n：本次上游与合并均未涉及 `web/` 文件，未重复运行 `bun run i18n:sync`、`vitest` 或 `bun run build`（后续 tag 触发的 Docker / Release 工作流已完整构建前端）。

#### 发布与工作流

- 版本：`v1.1.237`（在合并记录提交 `a421fd45f` 之后通过 `chore(release): bump version to v1.1.237` 更新 `VERSION` 并保留末尾换行）
- 标签：`v1.1.237`（轻量 tag，打在版本提交 `e3ea2d39d81f620028b95737e9ea117a4a86a4a0` 上）
- 推送：`main_sunnchao` 分支与 `v1.1.237` tag（`e3ea2d39d`）推送至 `origin`
- 工作流监测（tag 触发；`Build Electron App` 已随 `#8916` 下线，未触发）：
  - `Publish Docker image (Multi Registries, native amd64+arm64)` — run `53288941622`（https://github.com/sunnchao/new-api/actions/runs/53288941622）：整体 `success`（`11:09:16Z -> 11:15:04Z`，总耗时 `5m48s`；`Build & push (amd64) [native]` job `165028714947` `4m57s`、`Build & push (arm64) [native]` job `165028715262` `5m23s`、`Create multi-arch manifests (Docker Hub)` job `165030559123` `0m17s` 均一次性成功）。
    - 独立核验 `ghcr.io/sunnchao/new-api` 与 `docker.io/sunchaowang/new-api` 的 `:v1.1.237` 与 `:latest`，4 个引用均一致：
      - OCI Index digest：`sha256:804527266c5259e1c57ab3b4bbfe66b4c392113af4523f0e7044c126465146c9`
      - `linux/amd64` manifest digest：`sha256:db5a1f14d6e914a860e06d926709eba56fcdfbaaae7335af5acb4536989c375d`
      - `linux/arm64` manifest digest：`sha256:88c51cbb9b33764f6c89fb84a89e8c7073fce733c29e103cc1f5b9a90a9a36ff`
      - 两个仓库双架构标签均为 `org.opencontainers.image.version=v1.1.237`、`org.opencontainers.image.revision=e3ea2d39d81f620028b95737e9ea117a4a86a4a0`。
  - `Release (Linux, macOS, Windows)` — run `53288941621`（https://github.com/sunnchao/new-api/actions/runs/53288941621）：整体 `success`（`11:09:16Z -> 11:16:06Z`，总耗时 `6m50s`；`Linux Release` job `165028715236` `4m32s`（含 amd64 无 AVX 启动校验与 arm64）、`macOS Release` job `165028715214` `6m19s`、`Windows Release` job `165028714876` `6m46s` 均一次性成功）。
    - Release 页面：https://github.com/sunnchao/new-api/releases/tag/v1.1.237（发布于 `2027-01-02T11:13:36Z`，全部 8 个附件均已上传）：
      - `new-api-v1.1.237`（`156111010` bytes，`sha256:a41ef987a7aba418217ad11c3b43baf1d30bea09a2ce859ae8f67656c0afbcf8`）
      - `new-api-arm64-v1.1.237`（`150405385` bytes，`sha256:86b00eb4441891536e06120a04099322ae5bd14b7d5a9f213e0639eecb1069f2`）
      - `new-api-macos-v1.1.237`（`186105330` bytes，`sha256:3d6672e611691bb6085be6e38f5028480ec019a68576666459d2a4fae05f3c17`）
      - `new-api-v1.1.237.exe`（`158146560` bytes，`sha256:020a25b49a40a6eadc5dedc538c673583e4aeb761ff9bea48b1f2fd7c15e8efc`）
      - `checksums-linux.txt`（`172` bytes，`sha256:144f4c2da562b9e2b44ad8605f4306f38f49d42dfc51508c2619d6e53a6d67d4`）
      - `checksums-macos.txt`（`89` bytes，`sha256:48e4fab1e921e731a060d100def2c46945bec044eebcdc072ee43e7e538da9d9`）
      - `checksums-windows.txt`（`87` bytes，`sha256:98dfc0f0c821de3f500e93117bb0433f8b5f12b9200ccbc44ca4dd829c693276`）
      - `THIRD-PARTY-LICENSES.md`（`53840` bytes，`sha256:1ae615716438d89fd69e57e8cb54d20e7d0a00e2372e8a6a1f538359aadea548`）

### 2027-01-02 — 合并 upstream/main 到 main_sunnchao（版本 v1.1.238）

#### 基本轨迹

- 合并提交：`f2254af0f`（`f2254af0f136449c881cd205475e9a66f07e63d1`） — `Merge upstream/main into main_sunnchao`
- 合并前本地 HEAD / `origin/main_sunnchao`：`59515ccbe`（`59515ccbe20c40d2ed0a24c19cb68b2b4bbe2b0e`，`docs: record v1.1.237 workflow results in merge SOP`）
- 上游 HEAD：`5f95de0b1`（`5f95de0b1c63403f90cfbd269de2496cb103e1b0`，`fix(relay): isolate channel retries and stop writing to partial speech responses (#8942)`）
- merge-base：`37108f3bf`（`37108f3bf7d87d974bae379dd9d5acb5b0038022`）
- 上一次上游同步：`8873bc0cd`（将 `37108f3bf` 合入本地 `ad784ec00`）
- 合并前本地独有提交（自上次上游同步以来，first-parent）：
  - `a421fd45f` `docs: record v1.1.237 upstream merge in merge SOP`
  - `e3ea2d39d` `chore(release): bump version to v1.1.237`
  - `59515ccbe` `docs: record v1.1.237 workflow results in merge SOP`
- 上游新增提交：3 个，涉及 11 个文件，`+430 / -47`
- 合并提交相对本地第一父提交：11 个文件，`+430 / -47`
- 上游最新 Tag / Release：仍为 `v1.0.0`（无新 Tag / Release）

#### 上游提交清单（`37108f3bf..5f95de0b1`）

- `a542445ee` fix(zhipu_4v): forward supported response formats (#8927)
- `3a452a5c1` fix(task): refund pending tasks when their channel was deleted (#8944)
- `5f95de0b1` fix(relay): isolate channel retries and stop writing to partial speech responses (#8942)

#### 冲突文件与解决方案

- 本次合并无内容冲突（0 个冲突文件）。
- 全部 3 个重叠文件均自动合并通过，逐一复核确认本地定制与上游修复语义兼容并完整共存：
  - `controller/relay.go`：保留本地 `model.RecordErrorLog`（含 `user_agent`）、`TokenBackupGroup`、`HandleGroupRatio` 与 `TaskBillingContext.SubscriptionBillingMode`；合入语音流已输出部分音频后的早退保护（`relayInfo != nil && relayInfo.RelayMode == relayconstant.RelayModeAudioSpeech && c.Writer.Written()`，置于 `Content-Type` 覆盖与 `RecordErrorLog` 之前，与既有 SSE 错误早退分支一致，避免向音频流追加 JSON 错误，同时 `logger.LogError` 与 `perfmetrics.RecordRelayResult` 仍记录失败）、每次渠道重试重置 `relayInfo.IsStream`、`relayInfo.RequestURLPath` 与请求头 `Content-Type`，并移除 `executeTaskSubmissionWith` 中已移至 `InitChannelMeta` 的 `RuntimeHeadersOverride` / `UseRuntimeHeadersOverride` 手动清零。
  - `middleware/distributor.go`：保留本地 `service.CaptureUsageLogClient(c)`（`client_name` 采集）、订阅专属分组解锁校验（`service.IsGroupUnlockedBySubscription`）与 `TokenBackupGroup`；合入 `SetupContextForSelectedChannel` 每次选渠清空 `common.UpstreamRequestIdKey` 并无条件覆写 `constant.ContextKeyChannelOrganization`（防止跨渠道重试串用上一渠道请求 ID 或组织头）。
  - `relay/common/relay_info.go`：保留本地 `SubscriptionBillingMode`；合入 `InitChannelMeta` 重置 `RuntimeHeadersOverride`、`UseRuntimeHeadersOverride` 与 `ParamOverrideAudit`。

#### 合并复核说明

- 已按强制门禁通读 `.agents/rules/billing.md`；本次合并无 `relaykit/`、`tokenkit/`、`pluginkit/`、`web/`、`model/`、GORM schema 或数据库迁移变更，仅改动 Go 代码（11 个文件）。
- **行为变化与语义核查**：
  - `#8927`（`relay/channel/zhipu_4v/relay-zhipu_v4.go`）：流式与非流式对话均仅透传 `response_format.type` 为 `"text"` 或 `"json_object"` 的字段，忽略 `nil`、空值与 `"json_schema"` 等不支持格式。
  - `#8944`（`service/task_polling.go`）：渠道缓存未命中时通过 `model.GetChannelById(channelId, false)` 二次确认，仅在 `errors.Is(err, gorm.ErrRecordNotFound)` 时调用 `failTasksFromPoll(ctx, nil, tasks, ...)`，数据库临时错误或缓存滞后则保留任务等待下轮轮询；仅由 `UpdateWithStatus` CAS 赢家调用 `finalizeTerminalTask(ctx, nil, task, ...)` 经 `RefundTaskQuota` -> `taskAdjustFunding` 退款（同时兼容本地钱包、按次订阅与配额超支订阅路径）；轮询映射改用本地任务主键 `strconv.FormatInt(task.ID, 10)` 作为键，避免跨渠道共享上游任务 ID 时相互覆盖。
  - `#8942`（`controller/relay.go`、`middleware/distributor.go`、`relay/channel/volcengine/tts.go`、`relay/common/relay_info.go`）：渠道重试隔离并重置 `IsStream`、`RequestURLPath`、`Content-Type`、`UpstreamRequestIdKey`、`ContextKeyChannelOrganization`、`RuntimeHeadersOverride`、`UseRuntimeHeadersOverride` 与 `ParamOverrideAudit`；Volcengine WebSocket TTS 在已写入部分音频后失败时追加 `types.ErrOptionWithSkipRetry()` 禁止故障转移，首段音频前仍允许重试，且 `controller/relay.go` 对已写入的 `RelayModeAudioSpeech` 失败直接返回（不覆盖 `Content-Type`、不追加 JSON 错误，也不再走该 `defer` 尾部的 `RecordErrorLog`）。
- **自有定制保留核查**：
  - `model/topup.go` 6 处 `GrantTopupCampaignBonus` 钩子完整保留（第 `313`、`378`、`611`、`680`、`737`、`796` 行）。
  - `target_tier_index` 与手动调档审计兼容逻辑完整保留（`controller/topup_campaign.go`、`model/audit_other.go`、`web/src/features/usage-logs/`）。
  - `CompleteSubscriptionOrder` 全部活跃调用方第 5 参数 `c.ClientIP()` / `callerIp` 完整保留（`controller/subscription_payment_epay.go`、`controller/topup_creem.go`、`controller/topup_stripe.go`、`controller/topup_waffo_pancake.go`）。
  - `RequestIp` 与 `client_name` 客户端名称列完整保留（`model/log.go`、`service/log_client.go`、`controller/log.go`、`web/src/features/usage-logs/`）。
  - Chirou/Sub2API OAuth 与额度迁移（`SUB2API_SSO_ENABLED`、`SyncTopicSub2APIOAuth`、`ReloadSub2APIOAuthCache`）与推广导航（`PromotionNavContent`）完整保留。
  - Electron 桌面端保持下线状态（`electron/` 与 `.github/workflows/electron-build.yml` 均无已跟踪文件，安装向导桌面桥接未重新引入）。
- 全量变更清单可用 `git diff --name-status 59515ccbe f2254af0f` 追溯。

#### 验证结果

- 格式、空白与冲突标记：`gofmt -l`（全部 11 个变更 `.go` 文件）、`git diff --cached --check` 与冲突标记检索均通过。
- Go 编译与定向测试（`go version go1.26.12 darwin/arm64`，因磁盘剩余空间紧张使用 `-p 1` 串行执行）：
  - `go build ./...`：`PASS`（全部包编译通过）。
  - `go test -p 1 -count=1 ./relay/channel/zhipu_4v`：`PASS`（`1.283s`）。
  - `go test -p 1 -count=1 ./relay/common`：`PASS`（`0.764s`）。
  - `go test -p 1 -count=1 ./middleware`：`PASS`（`2.341s`）。
  - `go test -p 1 -count=1 ./service`：`PASS`（`15.683s`）。
  - `go test -p 1 -count=1 ./router`：`PASS`（`10.266s`，含 `TestRetryOnAnotherChannelStartsFromTheClientRequest`、`TestSpeechDisconnectRetriesOnlyBeforeAudio`）。
  - `go test -p 1 -count=1 -skip 'TestRelayKeepAlive' ./controller`：`PASS`（`57.868s`）。
  - `go test -p 1 -count=1 .`：`PASS`（`1.324s`）。
  - 新增定向回归用例复跑（`TestRequestOpenAI2Zhipu`、`TestSetupContextForSelectedChannelReplacesOrganizationOnRetry`、`TestInitChannelMetaResetsPerAttemptStreamStateAndPreservesRequestState`、`TestPollingTasksWithoutChannel`、`TestPollingSameUpstreamIDOnDifferentChannels`）：全部 `PASS`（`0.746s`、`1.081s`、`0.383s`、`0.806s`）。
  - 既有基线：`go test -p 1 -count=1 -run 'TestRelayKeepAlive' ./controller` 仍在 `controller/relay.go:131` -> `model.RecordErrorLog` -> `common.RedisHGetObj`（`common/redis.go:167`）触发既有 nil-Redis panic（非本次合并引入）。
- **本机磁盘限制说明**：`go test ./... -run '^$' -count=1` 并发链接全部测试包时，`/System/Volumes/Data`（仅剩 `1.2Gi` 可用，`~/Library/Caches/go-build` 占用 `82G`）触发 `No space left on device`；改为逐包串行预编译检查时前 50 个额外包均通过，于 `relay/channel/sub2api` 链接阶段再次受剩余空间（`384Mi`）限制中止。本次全部变更包编译与单测以及根模块 `go build ./...` 均已通过，全量冷构建另由后续 Docker / Release 工作流在干净 runner 上验证。
- **数据库联调说明**：本次变更无 schema / 迁移 / 原生 SQL 修改；本机无 `mysqld` / `postgres` / `mysql` / `psql`，`/Volumes/T7 Mac/工作/docker` 未挂载且 OrbStack 未运行，未执行真实 MySQL / PostgreSQL 联调（SQLite 测试库下 `service`、`controller`、`router` 单测均通过）。
- `relaykit/`、`tokenkit/`、`pluginkit/` 与 `web/` 本次无变更，未重复运行子模块或前端校验。

#### 发布与工作流

- 版本：`v1.1.238`（在合并记录提交 `eb3292e86` 之后通过 `chore(release): bump version to v1.1.238` 更新 `VERSION` 并保留末尾换行）
- 标签：`v1.1.238`（轻量 tag，打在版本提交 `71e733ca83d1af1940920f798cc701404788e02d` 上）
- 推送：`main_sunnchao` 分支与 `v1.1.238` tag（`71e733ca8`）推送至 `origin`
- 工作流监测（tag 触发；`Build Electron App` 已随 `#8916` 下线，未触发）：
  - `Publish Docker image (Multi-arch)` — run `53295696175`（https://github.com/sunnchao/new-api/actions/runs/53295696175）：整体 `success`（`12:12:54Z -> 12:19:12Z`，总耗时 `6m18s`；`Build & push (amd64) [native]` job `165049882792` `5m55s`、`Build & push (arm64) [native]` job `165049882954` `5m33s`、`Create multi-arch manifests (Docker Hub)` job `165051978801` `0m19s` 均一次性成功）。
    - 独立核验 `ghcr.io/sunnchao/new-api` 与 `docker.io/sunchaowang/new-api` 的 `:v1.1.238` 与 `:latest`，4 个引用均一致：
      - OCI Index digest：`sha256:512d261012d29d36fcb75f2e79add3ad8c645a0ebf99a12b5bed24b9b9417a1d`
      - `linux/amd64` manifest digest：`sha256:2e9ea453b1aa7cdb09f715be69c480dcd576a1d3df402a6a346e979990360099`
      - `linux/arm64` manifest digest：`sha256:71a21b9c3cb38fb4a48876d8a1a2ccba8ec2ec58a37bd7c48620c8fba0fb3df5`
      - 两个仓库双架构标签均为 `org.opencontainers.image.version=v1.1.238`、`org.opencontainers.image.revision=71e733ca83d1af1940920f798cc701404788e02d`。
  - `Release (Linux, macOS, Windows)` — run `53295696076`（https://github.com/sunnchao/new-api/actions/runs/53295696076）：部分成功（整体 `failure`）。`Linux Release`（job `165049882845`，`5m13s`，含 amd64 无 AVX 启动校验与 arm64）与 `Windows Release`（job `165049883128`，`7m06s`）均一次性成功并发布至 `v1.1.238` Release（https://github.com/sunnchao/new-api/releases/tag/v1.1.238，发布于 `2027-01-02T12:17:56Z`，当前已上传 6 个附件）：
    - `new-api-v1.1.238`（`156111010` bytes，`sha256:a2b99d2759bfede81a14edf736451283134a31972463b86cdf689d7f23d49091`）
    - `new-api-arm64-v1.1.238`（`150405385` bytes，`sha256:006b0df8c86f114738a363ff177344462c89bd58ba69f8859950ea6414281a0c`）
    - `new-api-v1.1.238.exe`（`158147072` bytes，`sha256:267257cc49c84ac11f070d432b063688f482c6665a4ceb4c948627a82ab2504e`）
    - `checksums-linux.txt`（`172` bytes，`sha256:d91897948ce5e6be81329796e29404bc58a0c26569ca3b3502ce5203509f9573`）
    - `checksums-windows.txt`（`87` bytes，`sha256:5e8bfe81bc7b9728fa92987b92e9b79d4ede987d196841377f1cd1833553ba4e`）
    - `THIRD-PARTY-LICENSES.md`（`53840` bytes，`sha256:1ae615716438d89fd69e57e8cb54d20e7d0a00e2372e8a6a1f538359aadea548`）
    - `macOS Release` 首次（job `165049883181`，`12:12:54Z -> 12:27:55Z`）与 `gh run rerun 53295696076 -R sunnchao/new-api --failed` 重跑（job `165055517114`，`12:29:00Z -> 12:44:01Z`）均因 GitHub 托管 macOS arm64 runner 容量不足未分配到机器（`steps: 0`，满 `15m01s` 后 `cancelled`，报错 `The job was not acquired by Runner of type hosted even after multiple attempts`，附注 `Due to capacity constraints, jobs targeting macOS arm64 runners may experience longer queue times.`），待容量恢复后可执行 `gh run rerun 53295696076 -R sunnchao/new-api --failed` 补齐 `new-api-macos-v1.1.238` 与 `checksums-macos.txt`。

### 2027-01-02 — 合并 upstream/main 到 main_sunnchao（版本 v1.1.239）

#### 基本轨迹

- 合并提交：`f74cb613b`（`f74cb613b4a288edd6c22372d4eda55b0a026c94`） — `Merge upstream/main into main_sunnchao`
- 合并前本地 HEAD / `origin/main_sunnchao`：`1b8f5e3ea`（`1b8f5e3ead003ca964555051994ce21da2f6760f`，`docs: record v1.1.238 workflow results in merge SOP`）
- `origin/main`：保持 `d59561fd6`（`d59561fd6c62ca09f014fd2ac44639be5fe28762`）不变（按 SOP 与协调者确认，仅同步 `main_sunnchao`）
- 上游 HEAD：`1b2c423fd`（`1b2c423fde6b0a2b16fb970fe6aa9460b01e1e03`，`fix(tokens): reject blank names and show IDs for unnamed tokens (#8958)`）
- merge-base：`5f95de0b1`（`5f95de0b1c63403f90cfbd269de2496cb103e1b0`）
- 上一次上游同步：`f2254af0f`（将 `5f95de0b1` 合入本地 `59515ccbe`）
- 合并前本地独有提交（自上次上游同步以来，first-parent）：
  - `eb3292e86` `docs: record v1.1.238 upstream merge in merge SOP`
  - `71e733ca8` `chore(release): bump version to v1.1.238`
  - `1b8f5e3ea` `docs: record v1.1.238 workflow results in merge SOP`
- 上游新增提交：2 个（较巡检初检 `088f6c084` 外新增 `#8958`），涉及 47 个文件，`+870 / -260`
- 合并提交相对本地第一父提交：47 个文件，`+869 / -260`
- 上游最新 Tag / Release：仍为 `v1.0.0`（无新 Tag / Release）

#### 上游提交清单（`5f95de0b1..1b2c423fd`）

- `088f6c084` fix(billing): avoid charging cached image input twice (#8956)
- `1b2c423fd` fix(tokens): reject blank names and show IDs for unnamed tokens (#8958)

#### 冲突文件与解决方案

| 文件 | 解决方案 |
| --- | --- |
| `web/src/features/usage-logs/components/common-log-mobile-card.tsx` | 仅 `@/lib/format` 与 `@/lib/utils` 导入块冲突：同时保留上游新增 `hasTokenName` 与本地 `cn`；其余改动（`tokenName = logTokenName(log, t)`、`wrapLabel`、以及本地 `client`、`request_ip`、`balanceMigration`、`getDisplayLogQuota`、`cacheHitRate`）完整共存。 |

- 其余 21 个本地与上游重叠文件（`controller/token.go`、`controller/token_test.go`、`model/usedata_flow_test.go`、`pkg/billingexpr/expr.md`、`service/tiered_settle.go`、`service/tiered_settle_test.go`、`web/src/features/keys/components/{api-keys-columns,api-keys-mutate-drawer}.tsx`、`web/src/features/keys/lib/api-key-form.ts`、`web/src/features/usage-logs/components/__tests__/{detail-preview,mobile-card}.test.tsx`、`web/src/features/usage-logs/components/columns/common-logs-columns.tsx`、`web/src/features/usage-logs/components/dialogs/details-dialog.tsx`、`web/src/features/usage-logs/lib/format.ts` 及全部 7 个 `web/src/i18n/locales/*.json`）均自动合并通过，无语义冲突。

#### 合并复核说明

- 已按强制门禁通读 `.agents/rules/billing.md`、`pkg/billingexpr/expr.md`、`web/AGENTS.md` 与 `.agents/skills/i18n-translate/SKILL.md`；本次合并无 `pluginkit/`、`tokenkit/`、GORM schema 或数据库迁移变更。
- **行为变化与语义核查**：
  - `#8956`（计费防重复计费与 Gemini/OpenAI 图片缓存明细透传）：
    - `service/text_quota.go` 新增 `imageCacheOverlap(usage)`，校验 `cached`、`images` 非负且不超过 `PromptTokens`，无有效拆分时仅扣减总量必然重叠的下界 `max(0, images-(PromptTokens-cached))`，有效拆分时按 `CachedTokensDetails.ImageTokens` 扣减（同时校验 `TextTokens`/`AudioTokens` 剩余边界）；倍率计费（非 Claude 语义且非 `legacyClaudeDerived`）仅将扣除重叠后的非缓存图片计入 `dImageTokens`，保留 `summary.ImageTokens` 原始值。
    - `service/tiered_settle.go` 在 `!isClaudeUsageSemantic && (separateImageAndCache || usedVars["img_cr"])` 时复用 `imageCacheOverlap`：引用 `img_cr` 且拆分有效时单独拆分 `imgCR` 并同时扣减 `cr` 与 `img`；否则同时引用 `img` 与 `cr` 时仅从 `img` 扣除 `overlap`（缓存图片留在 `cr` 计费，避免重复计费）；无 `cr` 价格的表达式仍按全部图片输入计费；无效明细继续记 `SysError`。
    - `relaykit/dto/` 与 `relaykit/relayconvert/` 统一 `GeminiUsageMetadata.InputTokenDetails` / `SetPromptUsage` 及克隆/判定逻辑，在 Gemini 与 OpenAI 双向响应及流式转换中保留图片计数与缓存模态明细（`CacheTokensDetails`），并同步更新 `pkg/billingexpr/expr.md` 与相关单测。
  - `#8958`（令牌空白名拦截与未命名令牌 ID 展示）：
    - `controller/token.go` 新增 `tokenNameContent` 正则（`[^\p{Z}\p{Cc}\p{Cf}]`）与 `validateTokenName`，在 `AddToken` 与非 `statusOnly` 的 `UpdateToken` 拒绝空/仅分隔符/控制符/格式符名称（保留正常名称中的 emoji 连接符与本地 `MjModel`/`BackupGroup`/`ResetTokenKey` 逻辑）。
    - `model/usedata_flow.go` 将 `FlowQuotaData.TokenName` 改为 `*string`（`gorm:"-"`，无 SQL/schema 变更），已删除令牌省略 JSON `token_name` 字段，现存空名令牌保留 `""` 以便前端区分“已删除”与“未命名”。
    - 前端在 `web/src/lib/format.ts` 新增 `hasTokenName` / `formatTokenName`，在 `StatusBadge` 新增 `wrapLabel`，更新密钥管理、用量日志（桌面表格、移动端卡片、详情弹窗、`useLogSensitiveVisible` 隐私遮罩及 `copyText`）与看板流向图筛选（敏感模式隐藏敏感筛选标签与失效令牌 ID，保留公开模型名）；7 个语言文件新增 `Token name cannot be empty` 与 `Unnamed token #{{id}}`。
- **自有定制保留核查**：
  - `model/topup.go` 6 处 `GrantTopupCampaignBonus` 钩子完整保留（第 `313`、`378`、`611`、`680`、`737`、`796` 行）。
  - `target_tier_index` 与手动调档审计兼容逻辑完整保留（`controller/topup_campaign_admin_test.go`、`web/src/features/usage-logs/`）。
  - `CompleteSubscriptionOrder` 全部活跃调用方第 5 参数 `c.ClientIP()` / `callerIp` 完整保留（`controller/subscription_payment_epay.go`、`controller/topup_creem.go`、`controller/topup_stripe.go`、`controller/topup_waffo_pancake.go`）。
  - `RequestIp` 与 `client_name` 客户端名称列完整保留（`model/log.go`、`controller/log.go`、`web/src/features/usage-logs/`）。
  - Chirou/Sub2API OAuth 与额度迁移（`SUB2API_SSO_ENABLED`、`SyncTopicSub2APIOAuth`、`ReloadSub2APIOAuthCache`）与推广导航（`PromotionNavContent`）完整保留。
  - Electron 桌面端保持下线状态（`electron/` 与 `.github/workflows/electron-build.yml` 均无已跟踪文件）。
- 全量变更清单可用 `git diff --name-status 1b8f5e3ea f74cb613b` 追溯。

#### 验证结果

- 格式、空白与冲突标记：`gofmt -l`（全部变更 `.go` 文件）、`git diff --cached --check` 与冲突标记检索均通过。
- 独立子模块：`cd relaykit && GOWORK=off go build ./... && GOWORK=off go test ./... -count=1` 全部通过（含 `dto` `0.971s`、`match` `0.564s`、`relayconvert` `0.721s`、`gemini_chat` `0.673s`、`oai_chat` `0.599s`、`oai_responses` `0.589s`、`kitutil` `0.980s` 等全部有测试包）。
- 根模块编译与测试（`go version go1.26.12 darwin/arm64`）：
  - `go test ./... -run '^$' -count=1`：全部 Go 测试包编译通过。
  - `go test ./service ./model -count=1`：全部通过（`service` `15.658s`、`model` `12.967s`）。
  - `go test ./controller -skip 'TestRelayKeepAlive' -count=1`：通过（`64.907s`）。
  - `go test . -count=1`：通过（`1.664s`）。
  - `go build ./...`：通过（在前端生产构建完成后执行）。
  - 既有基线：`go test -run 'TestRelayKeepAlive' -count=1 ./controller` 仍在 `controller/relay.go:131` -> `model.RecordErrorLog` -> `model.GetUserSetting` -> `model.getUserSettingCache`（`model/user_cache.go:210`）触发既有 nil-Redis panic（非本次合并引入）。
- 数据库说明：`model/usedata_flow.go` 仅变更内存结构体/JSON 字段类型为 `*string`（`gorm:"-"`），无 schema/迁移/SQL 语句变更；本机无 `mysql`/`psql` 且 OrbStack Docker 守护进程未运行（`docker.sock` 不存在），未运行真实 MySQL / PostgreSQL 实例验证。
- 前端与 i18n（Bun `1.4.3`）：
  - 7 份 `web/src/i18n/locales/*.json` 均解析通过（各 `8147` 键，`missingCount: 0`、`extrasCount: 0`，新增 2 键在 7 语均已完整翻译且保留 `{{id}}`）；`bun run i18n:sync` 结果与基线一致（`untranslatedCount`: `ja: 5`、`ru: 7`、`zh: 3`，其余为 `0`），已还原 `_reports/*.untranslated.json` 并移除临时 `_sync-report.json`。
  - 定向 Vitest：8/9 文件通过（90/90 已执行用例通过），含 `languages.test.ts`（3）、`token-name.test.ts`（3）、`usage-log-headers.test.ts`（7）、`flow-tooltip.test.ts`（4）、`node-filter.test.tsx`（2）、`mobile-card.test.tsx`、`detail-preview.test.tsx`（39）、`api-keys-mutate-drawer.test.tsx`（11）。
  - 既有基线（本次合并未引入）：
    - `api-key-listing.test.tsx` 因 `web/src/features/keys/components/api-keys-columns.tsx:43,48` 既有重复导入 `ApiKeyTimestampCell` 转换失败。
    - `oxfmt --check`（23 文件）提示 `api-keys-columns.tsx` 与 `api-keys-mutate-drawer.tsx` 既有格式差异。
    - `oxlint`（23 文件）报告 8 warnings、6 errors（`api-keys-columns.tsx:43` 重复导入、`api-key-listing.test.tsx:87`、`mobile-card.test.tsx:72`、`flow-charts.tsx:277` 既有 `useEffect`、`api-keys-mutate-drawer.tsx:314,555`），均非本次合并新增。
    - `bun check -b` 共 101 errors / 40 files（受影响 4 文件均为既有基线：`api-keys-mutate-drawer.test.tsx:327` 缺 `backup_group`、`api-keys-columns.tsx`、`api-keys-mutate-drawer.tsx:118` `ReactNode`、`common-logs-columns.tsx` 未使用导入），无新增 TS 错误。
  - 生产构建：`cd web && DISABLE_ESLINT_PLUGIN='true' bun run build` 通过（`5.29s`，总计 `69210.5 kB`，gzip `21534.2 kB`）。

#### 发布与工作流

- 版本：`v1.1.239`（在合并记录提交 `ee1eec791` 之后通过 `chore(release): bump version to v1.1.239` 更新 `VERSION` 并保留末尾换行）
- 标签：`v1.1.239`（轻量 tag，打在版本提交 `ed7a097296479ccb30ffe313f082b7ad9a9c619a` 上）
- 推送：`main_sunnchao` 分支与 `v1.1.239` tag（`ed7a09729`）推送至 `origin`；`origin/main` 保持 `d59561fd6c62ca09f014fd2ac44639be5fe28762` 未改动
- 工作流监测（tag 触发；`Build Electron App` 已随 `#8916` 下线，未触发）：
  - `Publish Docker image (Multi-arch)` — run `53307974112`（https://github.com/sunnchao/new-api/actions/runs/53307974112）：整体 `success`（`14:05:27Z -> 14:12:34Z`，总耗时 `7m07s`；`Build & push (arm64) [native]` job `165088438020` `4m47s`、`Build & push (amd64) [native]` job `165088438260` `6m42s`、`Create multi-arch manifests (Docker Hub)` job `165090861171` `0m20s` 均一次性成功）。
    - 独立核验 `ghcr.io/sunnchao/new-api` 与 `docker.io/sunchaowang/new-api` 的 `:v1.1.239` 与 `:latest`，4 个引用均一致：
      - OCI Index digest：`sha256:12cc35dd51d32d9620229e4c4c080a5fff7fba6b0d9ef4b281d5f64a905794d3`
      - `linux/amd64` manifest digest：`sha256:0e65a20a2a79402af16f5c81500d7ad7f7e4da387dcf3aa546a7215380f9eba2`
      - `linux/arm64` manifest digest：`sha256:e0e38d4e7250f78592243069971d53f9699fc9ccff68f51836c472ce73df89e2`
      - 两个仓库双架构标签均为 `org.opencontainers.image.version=v1.1.239`、`org.opencontainers.image.revision=ed7a097296479ccb30ffe313f082b7ad9a9c619a`。
  - `Release (Linux, macOS, Windows)` — run `53307974033`（https://github.com/sunnchao/new-api/actions/runs/53307974033）：整体 `success`（`14:05:27Z -> 14:12:23Z`，总耗时 `6m56s`；`Linux Release` job `165088437708` `5m48s`（含 amd64 无 AVX 启动校验与 arm64）、`macOS Release` job `165088438095` `4m11s`、`Windows Release` job `165088438108` `6m54s` 均一次性成功）。
    - Release 页面：https://github.com/sunnchao/new-api/releases/tag/v1.1.239（发布于 `2027-01-02T14:09:28Z`，全部 8 个附件均已上传）：
      - `new-api-v1.1.239`（`156119202` bytes，`sha256:b364a8eada4c5c251e94443b43d14ddfedd89ec2d9e94e4c9428c1dd9aa7dc66`）
      - `new-api-arm64-v1.1.239`（`150405385` bytes，`sha256:4d529f0fb3ec200c023cf062b5551e828eb595ff1e6a314e27e83c058a5eecdb`）
      - `new-api-macos-v1.1.239`（`186105922` bytes，`sha256:8fa79cb4c4f265df44f99476c502e4834e5ae2e2726af489ba5bbcffc4b69c01`）
      - `new-api-v1.1.239.exe`（`158154752` bytes，`sha256:70e4252f7cdef5896541dc953d7c47da47c779c6a750e9550beed302ed8f792d`）
      - `checksums-linux.txt`（`172` bytes，`sha256:d777e285c79cc0e48f7bd06a0835565c35ba427701431ac5cc7bc4b84d2110ea`）
      - `checksums-macos.txt`（`89` bytes，`sha256:cb2bbc2e329d81feb0aa3e66ff50b9180b985b2b3646866e5ba97216eb26cabf`）
      - `checksums-windows.txt`（`87` bytes，`sha256:6e8863c9808998615c11b1a0b906336ca12973934016fa14954410d42d277da9`）
      - `THIRD-PARTY-LICENSES.md`（`53840` bytes，`sha256:1ae615716438d89fd69e57e8cb54d20e7d0a00e2372e8a6a1f538359aadea548`）
