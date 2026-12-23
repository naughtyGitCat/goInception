# naughtyGitCat fork 变更历史

本文档记录 `naughtyGitCat/goInception` 相对于上游 `hanchuanchuan/goInception` 的变更，包含：
- Fork 分支模型与 cherry-pick 来源
- naughtyGitCat 独有的原创 commit
- 从其他活跃 fork 选择性引入的功能

> 各来源 fork 自己的内部变更，分别由各 fork 自行维护。例如 zmix999 相对 hanchuanchuan 的改造详见 [`zmix999-changelog.md`](./zmix999-changelog.md) —— 那是 zmix999 团队的工作记录，不是本 fork 的工作。本文件仅记录 **naughtyGitCat 这一层主动做的事**。

---

## 2026-12-23 — v1.3.15-ob-single-outcomes.1

- OceanBase `SINGLE_DML`、`SINGLE_DDL` 保持 13 列回执。目标语句执行直接返回有效的 MySQL 错误时，`stage_status` 可携带错误号和 SQLSTATE，例如 `Execute failed [mysql:1062:23000]`。超时等错误不能仅凭标记判定未生效，见[结果说明](./result.md)。
- 单步执行失败不再返回审核阶段的预估行数；读取影响行数失败也不再报告执行成功。失败行的 `0` 是占位值，不代表可以重试。

## 2026-12-23 — v1.3.14-ob-insert-select.1

- OceanBase 普通 CHECK 对单表 UPDATE 和显式列 INSERT SELECT 提前拒绝向非空普通列写入显式 NULL。省略列名时沿用既有审核规则，不按隐式列位置推断。
- OceanBase SINGLE_DML 支持受限的同库单源 INSERT SELECT。使用原始 FROM 和 WHERE 做受保护计数，仅允许 1～79,999 行，原文一次执行，不分批。详见[限制与隔离验证](./single-dml-homelab.md)。

## 2026-12-07 — v1.3.13-index-key-limit.1

- MySQL 8.0+ InnoDB 索引长度预检拆分单列与整键上限：单列按行格式（767 或 3072 字节），整键按实例页大小（768、1536 或 3072 字节）。MySQL 5.7 及以前保留原逻辑。
- OceanBase 4.0 及以上的 MySQL 模式对可确定长度的普通二级索引独立预检：16384 字节可通过，超过才报错，不套用 MySQL 的 3072 字节上限。未知版本、表达式或无法确定长度的索引交给数据库判断。

## 2026-11-25 — v1.3.12-merge-alter-table.1

- 在现有 MySQL 监听上新增 `INCEPTION MERGE_ALTER_TABLE '<SQL文本>'`：解析同一张表的两条及以上 `ALTER TABLE`，按原顺序合并 `ADD COLUMN`、普通非唯一 `ADD INDEX` 和不同列的 `MODIFY COLUMN`，返回 `schema`、`table`、`alterActions`。命令不连接目标库、不审核、不执行，也不使用会话默认库。
- 拒绝跨库表、混合库名限定、重复改同一列、无法保留语义的写法、删列、改名、`ALGORITHM`／`LOCK` 等。列类型审核策略不变。详见[协议、返回及错误清单](./merge-alter-table.md)。
- 未修改 `PARSE_ALTER_TARGET`、`PARSE_DML_TARGET` 的实现与契约，未新增全局保留字或端口；`merge_alter_table` 在命令外仍是普通标识符。本实现未部署，也未连接任何数据库。
- 验证：无外部数据库依赖的 session race 回归 116 项顶层、724 个子测试全部通过；parser／ast／format／types 通过。Homelab 隔离监听经真实 MySQL 协议验证四列 `AFTER` 依赖、混合动作、12 个拒绝样本、两个旧解析命令和 `SHOW VARIABLES`；实际 Python 2 客户端验证审批、执行前复检、正式表和影子表 SQL，后续审核与执行使用替身。未运行依赖外部数据库的完整 session 套件，未对目标 MySQL 执行 DDL。
- [GitHub Release](https://github.com/naughtyGitCat/goInception/releases/tag/v1.3.12-merge-alter-table.1) 提供 Linux AMD64 二进制及 `SHA256SUMS`。发布不等于部署，也不改 autowork。

## 2026-11-20 — v1.3.11-parse-dml-target.1（未部署生产）

- 在现有 MySQL 监听上新增 `INCEPTION PARSE_DML_TARGET '<SQL文本>'`，只解析一条单表 MySQL `UPDATE` 或 `DELETE`，返回写入目标的 `schema`、`table` 和 `schemaExplicit`。不连接目标或备份库，不审核或执行 SQL，不改 `PARSE_ALTER_TARGET` 的实现或契约。详见[用法、预期结果及 Vitess 对照](./parse-dml-target.md)。
- Homelab 通过真实 MySQL 协议与原 Vitess 可执行文件对拍 16 组：9 组识别到同一目标，另外 7 组按新契约明确拒绝。新命令不返回别名或 JOIN 表达式，不接受 `INSERT` 或批次；外层多语句拒绝、原 ALTER 命令与 `INCEPTION SHOW VARIABLES` 回归通过。
- 发布前离线回归：session 定向 race 101 个顶层测试、675 个子测试，0 失败、0 跳过；parser、AST、config、原生 DDL homelab 工具测试及 `CGO_ENABLED=0 go build ./...` 通过。未运行依赖外部数据库的完整 session 套件。
- [GitHub Release](https://github.com/naughtyGitCat/goInception/releases/tag/v1.3.11-parse-dml-target.1) 提供 Linux AMD64 二进制及 `SHA256SUMS`。发布不等于部署，也不切换 autowork 的 DDB DML 解析器。

## 2026-11-20 — v1.3.10-parse-alter-target.1（未部署生产）

- 在现有 MySQL 监听上新增 `INCEPTION PARSE_ALTER_TARGET '<SQL文本>'`：只解析一条 MySQL `ALTER TABLE`，返回原目标的 `schema`、`table` 和 `schemaExplicit`。未限定的库名为空；同表或异表的多条语句都拒绝，不返回部分结果。详见[用法、场景和预期返回](./parse-alter-target.md)。
- 分流在审核、目标连接及执行之前；不新增端口或全局保留字，不更改原有 PRINT/CHECK/EXEC，也不切换 autowork 的调用。
- Homelab 用同一批 13 条输入对照旧 Vitess binary：共同接受的 7 条表名一致；`ALGORITHM=INPLACE, LOCK=NONE` 从旧工具解析失败变为正确提取；旧工具对两条 ALTER 只返回第一张表，新命令明确拒绝。另验证了多语句外层请求拒绝和原有 `INCEPTION SHOW VARIABLES`。
- 发布前离线回归：session 定向 race 98 个顶层测试、630 个子测试，0 失败、0 跳过；parser、AST、config、原生 DDL homelab 工具测试及 `CGO_ENABLED=0 go build ./...` 通过。未运行依赖外部数据库的完整 session 套件。

## 2026-11-09 — v1.3.9-ob-native-ddl.1（候选版本，未部署生产）

- 新增默认关闭的 `--single-ddl`：一条物理连接执行一条表 DDL，显式 `--wait-timeout=1..7200`，backup 关闭且 trans=0。设置或回读失败则零 DDL，不重连、不重发。CHECK-only 能力标记为 `ob_single_ddl_native_v1`。
- OceanBase 离线分类收紧：ENUM/SET 复用 parser 逐项比较成员，大小写变化（包括 CI）保守归 Offline。大表由有效 MB 门槛或行数门槛判定；低估计或合法 0 行不能证明小表，小表必须经每条 ALTER 的 STRONG 限量读取确认。native 路径对大表离线 DDL 拒绝下发。
- 不改变全局默认阈值，也不启用或验收 OceanBase 上的 pt-osc/gh-ost。共享 MySQL、备份与 OSC 的真实执行兼容不由本版本代替。
- 发布前回归：`go build ./...` 通过；focused session `-race -run '^(TestOceanBase|TestOfflineDDL|TestSingleDDL|TestSingleDML|TestOBCount)'` 通过。同过滤非 race 计数为 82 个顶层测试加 557 个子测试，0 失败、0 跳过。parser、ast、config 与两个 homelab 工具测试通过。未运行完整 session 套件，既有 gocheck 聚合入口会访问 localhost。
- 11-09 homelab 记录属于这批源码：ENUM/SET 分类，以及补权后产品固定身份从普通/人工 HTTP 经共享 Runner 到实际 DDL 的验收，见本仓库 docs 与 Orchestrator `docs/ob-native-ddl-homelab-20261109.md`。发布二进制只额外核验 Linux `-V`，不把该历史链路记成在发布制品上重跑。
- 推送 `production` 与 GitHub Release 不部署、不重启生产服务，不改授权或生产开关。配对的 Orchestrator 仍在功能分支，不随本 tag 发布。

## 2026-11-08 — v1.3.8-manual-ddl-ast.2（参数可读性改名，候选版本尚未部署）

- 将摘要入口改为 `--enable-query-print-summary`（等价 `--query-print-summary=1`），内部字段 `QueryPrintSummary`、辅助函数/文件/测试与错误标识同步去掉参数层版本名；输出 `contractVersion: 1`、JSON字段、SHA、完整性、终止证明及禁止执行/备份语义不变。
- Orchestrator 0.1.9 同步发送新参数；此前 `.1`／0.1.8标签保持原样，不重写历史、不保留旧参数别名。部署须匹配新版生产者/消费者，先Go核summary再C#；中间旧消费者手工预检可能明确拒绝。旧原始PRINT与正常CHECK/DML/备份不变。
- 验证：先改新参数断言，旧实现 Go 2项／C#1项定向回归按预期失败；改名后 Go离线race 74顶层+192子用例=266 pass、0fail/0skip，新增关闭/旧名非别名与直接SourceOptions print-only覆盖；AST/parser、CGO0全包build及二进制入口冒烟通过。C#711隔离回归通过、build0错误（保留既有NU1902）。完整session-short此前既有依赖panic不在本轮重跑范围，不宣称完整Go套件全绿。证据 `/tmp/query-print-summary-{go-green-20261108.jsonl,go-parser-20261108.log,csharp-green-20261108.log,csharp-build-20261108.log}`。
- 本轮只做改名及回归，不重跑真实DB/RPC mutation链，不部署或修改审核授权；此前homelab真实链证据仍属于 `.1` 实现阶段，不冒充本次改名后的现场验证。

## 2026-11-08 — v1.3.8-manual-ddl-ast.1（历史候选版本，尚未部署）

- 新增 opt-in `--enable-query-print-v1`，复用现有 parser 输出版本化、camelCase 类型摘要、稳定动作、对象引用及 exact SQL SHA-256；旧 PRINT 五列与原始 AST 不变。成功 final commit 才输出 batchEnd；解析/来源/部分响应、parser warning 和未覆盖结构保守拒绝，execute/backup 强制关闭。
- 支持正常单表定义及窄 ALTER，包括 MEDIUMTEXT CHARACTER SET/COLLATE；TRUNCATE 与 DROP STATS 明确区分。补遍历 AST Accept 遗漏的列 REFERENCES 和表选项引用，不靠 SQL 禁词、原 AST 字段形状或内部数字枚举授权。
- Orchestrator 0.1.8 消费该契约，PRINT 与同原句/目标 CHECK 严格配对，锁内执行前重验；未知/旧 Go 明确拒绝。发布应先 Go、后 Orchestrator，不自动部署或变更权限。
- 验证：离线 race 72顶层+192子用例=264 pass，AST/parser、CGO0 build 及本机/Linux冒烟通过；homelab 20协议用例与33条HTTP断言、真实Meta/Go/新任务库/RPC/OB业务租户CREATE链通过，双start只1mutation，终态不重放，夹具/临时监听已清理。existing ALTER仍因审核视图SELECT不足被CHECK拒绝，未GRANT，不冒充TEXT扩容通过。
- 全 session-short 未绿：既有源初始化拒绝后的 audit defer nil panic，由无网络空host对照在基线7b1fd580与当前代码四路径复现；不是完整套件同环境基线复跑，仍明确保留完整测试失败。未改无关测试/环境、未启动localhost数据库。
- 契约与可执行fixture见 [AST v1说明](./manual-ddl-ast-contract-v1.md)；本轮集成原始证据在 `/tmp/manual-ddl-ast-integration-20261108/`，Orchestrator根docs附脱敏真实链JSON。候选标记不等于线上运行版本，本次不操作生产服务或五表DDL。

## 2026-11-05～11-06 — v1.3.7-ob-add-position.1（用户确认已部署生产）

2026-11-05 将 `fix/ob-add-column-position` 的修复提交 `4118e669` 快进合入实际工作分支 `production`，版本说明提交为 `bdbc39a9fdfd608ac8b1b0b090b2ffa66eec59fd`；注解 tag `v1.3.7-ob-add-position.1` 与 `origin/production` 已推送并回读核验，参考分支 `master` 不变。2026-11-06 用户确认新版本已部署到生产环境；此为用户报告，尚未独立核对线上运行版本/hash、当前日志或新工单审核结果，不能记为生产效果验收完成。

- 修复普通 `ADD COLUMN FIRST/AFTER` 被误报为 STORED：按 AST 区分普通列、VIRTUAL、真实 STORED 与 AUTO_INCREMENT，ADD 审核和 Online/Offline 分类共用判定；通用位置策略独立受 `check_column_position_change` 控制，真实 Offline 保护仍受 `check_offline_ddl` 控制，错误文案包含实际列名。
- OceanBase 完整版本与历史 `dbVersion` 大版本分域，版本探测不依赖返回行顺序，会话初始化清零；无法解析 OB 版本时拒绝继续审核。保留 OB 3.x 历史行为；普通 FIRST/AFTER 的明确支持线为 4.2.5、4.3.5、4.5.0（修订号不限），不外推未确认版本或 BEFORE。前序位置 warning 不再遮蔽后续真实 Offline 风险。
- 验证：专项61顶层+135子测试全通过、0skip；真实 OB 4.5.0.0 同SQL旧版level2误报、新版level0，千行 FIRST/AFTER 新列依赖/同锚点/VIRTUAL及数据、默认值、列序、table_id验收通过。4.2.5/4.3.5仅有官方文档和纯回归证据，不宣称真实内核验收；Online 不等于瞬时或不重写数据。
- 完整隔离 MySQL 5.7.21 native 测试通过：228个独立 suite 方法、12个包装重复执行，coverage67.2%。API 16个独立失败（coverage63.9%）在未改基线 `61724c80` 同环境完整重现，全部192个失败块断言签名及次数相同；其中禁用类型初始化缺口是真实既存服务问题，未混修。非session默认测试4个失败及static问题亦已确认既存；不宣称全仓全绿。real TiKV、race、leak未运行。
- [GitHub Release](https://github.com/naughtyGitCat/goInception/releases/tag/v1.3.7-ob-add-position.1) 已附 Linux amd64 静态二进制 `goInception-v1.3.7-ob-add-position.1-linux-amd64`（70,223,377 bytes）及 `SHA256SUMS`。二进制 SHA256 为 `204ab0fab8fa51b60e918fa318ed13fb82e8b6da5acf8dee309742e8167d6bfc`，GitHub API资产digest与本地一致；Linux实际 `-V` 冒烟确认新tag、完整bdbc39a9提交与production，不带dirty。先前隔离内核/完整集成测试使用相同修复源码，不冒充全部测试在该发布二进制上再次执行。
- 助手未执行生产部署/重启、修改配置/账号/灰度或重放原工单。原 DDL 已由用户手工执行，后续应以新测试场景验收，不能直接整单重提；用户手工执行结果尚未独立核验。历史版本与其当时状态保留，不以旧“未部署”描述覆盖当前用户确认。

## 2026-10-23 — v1.3.6-ob-lob-type.1（production `f950cc18` 上线）

用户完成构建并替换线上 goInception。`production` 现为 `1a17ede4`，其中代码提交 `f950cc18`，`83c6c8e9` 为测试补充、`1a17ede4` 为文档，两者不改变行为。

- 代码 `f950cc18`：`checkModifyColumn` 的列类型转换审核为 text/blob 家族补上方向判断——同家族扩容（tinytext < text < mediumtext < longtext，blob 同理）放行；缩容、跨家族（text ↔ blob，字符集 vs 二进制不等价）以及与非 LOB 类型互转仍报 `ER_CHANGE_COLUMN_TYPE`（errlevel=1）。动机是 `text -> mediumtext` 这类扩容被误判，导致下游把合法加长 DDL 判为失败（工单 469651190）。
- 上线前验证（Homelab，真实 MySQL 8.0.45，inception 块经 MySQL 协议整块发送）：`text -> mediumtext`、`blob -> longblob` 告警消失且 `--execute=1` 执行成功；`mediumtext -> text`、`text -> blob`、`varchar(100) -> text` 仍 errlevel=1。另在 `upstream/master` 基线上编译了改动前后的两个二进制做同款对照，结果一致。
- 线上复验（2026-10-26，`10.104.17.136:4000`，只读 `--check=1`，目标库 `10.104.0.128:4306/kefu_ticket_agents_test`）：工单原文 `text -> mediumtext` errlevel=0；同列 `text -> text` 对照 errlevel=0；跨家族 `text -> blob` errlevel=1；缩容 `mediumtext -> text` errlevel=1。四项都拿不到 `ER_INVALID_DATA_TYPE`，反证线上 `enable_blob_type` 确实生效。失败工单 469651190 本身尚未重新提交（日志最后一条 `2026-10-22 21:02:32` 为 DBA 驳回），autowork 按 `(flowId, version)` 去重，需要改版重新提交才会再调一次 goInception。
- 配置前提：`enable_blob_type` 必须为 true（默认 false），否则 text/blob 家族在更早的 `initDisableTypes()` 阶段就被 `ER_INVALID_DATA_TYPE` 拦下，走不到本次的类型转换审核。
- 版本：上线构建时尚未打 tag，二进制内 `git describe` 为 `v1.3.5-ob-single-dml.1-5-g1a17ede4`（随构建点变化）；随后在记录提交上补打注解 tag `v1.3.6-ob-lob-type.1` 作为该版本标记。同时向上游 `hanchuanchuan/goInception` 提了 PR #721（分支 `fix/text-blob-type-change-order`，基于 `upstream/master`），与线上这版是两条独立的线。

## 2026-10-16 — v1.3.5-ob-single-dml.1

用户批准将 `test/ob-session-timeout` 快进合入实际工作分支 `production`，推送目标为 `origin`（`naughtyGitCat/goInception`），不修改参考分支 `master`。

- 代码 `200751ad`：默认关闭的 `--single-dml` 安全模式，单 mutation、专用连接、会话超时、真实 COUNT 保护与无自动重发；COUNT 使用 WEAK/follower_first，mutation 使用 STRONG。
- 证据 `a28ca756`：Homelab 验收记录。用户确认 #30 结项；真实调用方暂停/DBA通知及 HTTP DDL 完整链留到线上测试，结项不代表这两项已通过。
- 本次发布前回归：`go test -vet=off ./session -run 'Test(SingleDML|OBCount)' -count=1`、`go test ./parser ./ast` 和 `go build` 通过。session 默认 vet 的历史 unreachable 问题未在本次修改，故该轮显式关闭 vet，不能宣称全包 vet 通过。
- 本次仅合并、版本标记和推送，不替换生产服务、不启用 Orchestrator 灰度；旧 MySQL、DDL 及非 single-dml 路径保持原契约。
- 版本沿用 Makefile 的 `git describe --tags` 注入机制，以 `v1.3.5-ob-single-dml.1` 标记此候选版本，历史 tag 保留。

## Linux amd64 编译与版本核验

在仓库根目录、实际工作分支 `production` 上编译。推荐使用已有 Makefile，自动注入版本、commit、分支、构建时间和 Go 版本：

```bash
GOOS=linux GOARCH=amd64 make server TARGET=goInception
```

Makefile 的 `GOBUILD` 已设置 `CGO_ENABLED=0`。产物为仓库根目录的 `goInception`，此命令只编译，不上传、不重启服务。

如需直接调用 `go build`，必须显式传入版本注入参数；裸 `go build` 不会自动填写 `-V` 展示的变量，输出会是 `None`：

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build \
  -ldflags "\
-X 'github.com/hanchuanchuan/goInception/mysql.TiDBReleaseVersion=$(git describe --tags --dirty)' \
-X 'github.com/hanchuanchuan/goInception/util/printer.TiDBGitHash=$(git rev-parse HEAD)' \
-X 'github.com/hanchuanchuan/goInception/util/printer.TiDBGitBranch=$(git branch --show-current)' \
-X 'github.com/hanchuanchuan/goInception/util/printer.TiDBBuildTS=$(date -u '+%Y-%m-%d %H:%M:%S')' \
-X 'github.com/hanchuanchuan/goInception/util/printer.GoVersion=$(go version)'" \
  -o goInception tidb-server/main.go
```

直接编译命令的构建时间使用 UTC；现有 Makefile 使用构建机本地时间，若需要 UTC 可在 Makefile 命令前加 `TZ=UTC`。

将 Linux 二进制复制到目标 Linux 机器后核验（macOS 不能直接运行此交叉编译产物）：

```bash
./bin/goInception -V
```

确认五项均非 `None`，commit 与候选源码一致、分支为 `production`。版本由 `git describe --tags --dirty` 生成：精确 tag 上是 `v1.3.5-ob-single-dml.1`；其后提交会带提交距离/hash，工作区有修改会带 `-dirty`，不得将 dirty 制品误记为干净 tag 制品。临时回归中的裸 `go build` 仅证明可编译，不是带发布元数据的制品。

## Fork 模型

本 fork 是 `hanchuanchuan/goInception` 的下游，**不是任何其他 fork 的下游**。`production` 分支基于 hanchuanchuan/master，按需从多个活跃 fork 挑选 commit 加上自己的 patch。

```
hanchuanchuan/goInception (remote: upstream)   ← 真正的上游，原作者，已基本停更
        │
        └──fork──► naughtyGitCat/goInception (remote: origin)
                     ├── master      与 upstream/master 同步参考
                     └── production  ← 实际工作分支
                            │
                            ├── 自己的原创 patch
                            ├── 从 zmix999/goInception 挑 (OB 适配、binlog 备份、parser 增强等)
                            ├── 从 oceanbase/goInception (Integration 分支) 挑 (OB Offline DDL、版本识别等)
                            └── 从其他 fork (xqiljkxw / young0 等) 按需挑
```

各 cherry-pick 来源在 git 中配置为独立 remote：

| Remote | 仓库 | 用途 |
|:--|:--|:--|
| `upstream` | `hanchuanchuan/goInception` | 真上游，跟踪 master |
| `origin` | `naughtyGitCat/goInception` | 本仓库 |
| `zmix999` | `zmix999/goInception` | cherry-pick 来源 |
| `oceanbase` | `oceanbase/goInception` | cherry-pick 来源 (Integration 分支) |
| `xqiljkxw` / `young0` 等 | 同名 fork | 按需 cherry-pick |

---

## naughtyGitCat 原创 commit

按时间倒序，作者 `naughtyGitCat <psyduck007@outlook.com>`：

| Commit | 日期 | 类型 | 说明 |
|:--|:--|:--|:--|
| `2f0a1fe5` | 2026-04-30 | docs | README Contact 段改为 fork 维护者邮箱 |
| `507a5e7f` | 2026-04-30 | docs | README 链接到 fork 自定义文档；删除 Financial Contributors |
| `fee67392` | 2026-04-30 | fix | OceanBase 允许 varchar/decimal 同类型扩长（之前一刀切禁止） |
| `dfcbff57` | 2026-04-11 | fix | result set 列定义的默认 charset 修复（OceanBase 字符集兼容） |
| `4fd89843` | 2026-04-11 | fix | skipSqlList 匹配时去掉末尾分号（避免漏匹配） |
| `7c311f48` | 2026-04-14 | fix | OceanBase online DDL 跳过 pt-osc（OB 原生支持，不需要外部工具） |

### 已合并到上游的 commit

以下 PR 已合并到 `zmix999/goInception:master`，未来 rebase production 时会被识别为重复并去重：

- `dfcbff57` + `4fd89843` → [zmix999/goInception#3](https://github.com/zmix999/goInception/pull/3) (merged)
- `7c311f48` → [zmix999/goInception#1](https://github.com/zmix999/goInception/pull/1) (merged)
- `fee67392` → [zmix999/goInception#4](https://github.com/zmix999/goInception/pull/4) (待审核)

---

## 历史 cherry-pick 内容

production 在 `upstream/master`（hanchuanchuan）的基础上叠加了多个 fork 的功能。从 git 历史看，相对 `upstream/master` 大约 ahead 1500 + commit（数字会随上游 / cherry-pick 增长而变）。

按来源分类：

### 从 zmix999/master cherry-pick

代表性内容（详见 [zmix999-changelog.md](./zmix999-changelog.md)）：

- OceanBase 适配：版本号解析、序列支持、DDL 冲突检测、pt-osc 适配
- 加密 binlog 备份：parser、session_backup
- parser 增强：column before、partition 检查、AS OF SNAPSHOT
- 测试 / 元数据 / 依赖升级

cherry-pick 进来的 commit patch-id 与 zmix999/master 上对应 commit 相同但 hash 不同。

### 从 oceanbase/Integration cherry-pick

OceanBase 团队在自己 fork 的 `Integration` 分支上做的 OB 增强，按主题挑选 + 主动跳过的方式同步。**当前累积在 `ob-integration-sync` 分支**（基于最新 production，含 production 全部内容 + OB Integration 9 个 commit）。需要 OB 列存 / Offline DDL 这套功能时，可以 fast-forward `production` 到 `ob-integration-sync` 把内容合进来。

已 cherry-pick 主题（截至 2026-05-28 第四轮）：

| 轮次 | 主题 |
|:--:|:--|
| Round 1 | Offline DDL 检查（`CheckOfflineDDL` 配置 / 7 个 OB DDL 错误码 / `session/oceanbase_check.go`） |
| Round 1 | OB 3.x / 4.x 大版本识别（`select version()` 解析 + 后续逻辑分流） |
| Round 1 | unsigned ↔ signed 整型转换支持 |
| Round 2 | `TABLE_MODE` 选项值校验 + `ALTER TABLE SET` 前缀 |
| Round 2 | OB 专属 table option：`REPLICA_NUM` / `BLOCK_SIZE` / `USE_BLOOM_FILTER` / `TABLET_SIZE` / `PCTFREE` |
| Round 2 | partition：`select from t partition(p)` 测试 |
| Round 3 | partition：SUBPARTITION BY RANGE/LIST + `VALUES IN (DEFAULT)`（partial — 跳过 TEMPLATE 变体） |
| Round 3 | partition：8 / 17 条非 TEMPLATE 测试用例 |
| **Round 4** | **OB 4.x storage options：`ORGANIZATION INDEX/HEAP` / `DELTA_FORMAT` / `ENABLE_MACRO_BLOCK_BLOOM_FILTER` / `MERGE_ENGINE` / `SKIP_INDEX_LEVEL` / `DYNAMIC_PARTITION_POLICY`** |

主动跳过：

- **SUBPARTITION TEMPLATE** —— 与 production 的 `parser.y` 中 `Expression` / `PredicateExpr` 优先级链产生 shift/reduce 冲突，goyacc 默认 `AllowConflicts: false` 直接拒绝。要 port 得整体同步 OB 的 expression 优先级声明，工作量超 cherry-pick 范畴。
- **WITH COLUMN GROUP 的部分测试** —— Round 4 中 5 条纯 column group 测试，因 HEAD 已有自己的 column group 实现（`ColumnGroupOption{Tp: ColumnGroupOptionType}` + `WithColumnGroupOpt`）与 OB 的（`ColumnGroupOption{Items: []ColumnGroupType}` + `ColumnGroupOpt`）AST/grammar 都冲突，且 HEAD Restore 输出 `WITH COLUMN GROUP (...)` 比 OB 期待多一个空格，未引入。功能上 HEAD 能 parse 该语法，仅 round-trip 格式不一致。

### 上游状态复查（2026-10-23）

以 `git ls-remote oceanbase` 为准（不看本地缓存）：`Integration` 仍是 `95c8f822`（2026-05-27），即 Round 4 的同步点，无新增提交；`oceanbase/master` 是纯上游 `cfb88db9`，不含 OB 内容。

唯一有新增的是旁支 `check-offline-ddl-err-message`：从共同祖先 `b8c391f4` 分出，落后 Integration 一个提交，另有 2 个自己未并入 Integration 的提交。

| 提交 | 日期 | 内容 |
|:--|:--|:--|
| `77602d78` | 2026-04-20 | 新增配置 `ob_online_ddl_skip_osc`（默认 false），OB 开启后统一跳过 pt-osc/gh-ost |
| `76080f70` | 2026-04-21 | 改为保守白名单分类器 `session/oceanbase_alter_classifier.go`：仅确认在线的 ALTER 才跳过 OSC，未识别语法保留 OSC；与 `check_offline_ddl` 解耦，另带约 320 行免数据库单测 |

**结论：暂不引入。** 这两个提交上游自己没并进 Integration（4 月提交、5 月的 Integration 更新未包含），开关默认关闭；且与本 fork 的 `7c311f48`（OB online DDL 跳过 pt-osc）语义重叠——我们的 `checkDDLOfflineOperation` 对未知语法是"跳过 OSC"，他们是"保留 OSC"，要采纳就得改线上 DDL 走向。可行性已验证：cherry-pick 到 production 时 `77602d78` 仅 `config/config.go` 一处插入点冲突，`76080f70` 干净合入，`go build` / `go vet` / `gofmt` 均通过。待上游把这两个提交并进 Integration 时再复核。

### 方法论沉淀

四轮 cherry-pick 过程中提炼的几条经验：

1. **多源 cherry-pick 模型下，"早期 cherry-pick 留下的同名实现"是最大的坑**。看到同名 struct / enum / grammar rule 时，先 grep 一下 HEAD 是不是已有不兼容版本（典型例子：Round 4 的 `ColumnGroupOption`）。
2. **`parser.y` / `parser.go` 关系**：`parser.go` 是 yacc 生成的状态机，由 `make parser` 自动生成。两份 fork 的 `parser.y` 即使只差几行，重新生成的 `parser.go` 状态编号会全部偏移 → 看起来几千行 diff，绝大部分是噪音。cherry-pick 时**只关心 `parser.y` 冲突**，`parser.go` 用 `git checkout --ours` 丢掉后重新 `make parser` 即可。
3. **`git cherry-pick` 在 AST 不兼容的语义重叠场景下必崩**，goyacc 会 panic 且 y.output 为空。这时改用**手工 Edit 加最小变更集**（不走 cherry-pick）比修 conflict 更省（典型例子：Round 4）。
4. **拆 commit 看价值**：上游 commit 标题往往涵盖多个改动，单独 cherry-pick 时只挑真正净增的部分。例如 95c8f822 标题是"column group + table options"，但 column group 部分 HEAD 已有，**真正的净价值是 6 个新 table options**。
5. **危险操作前打备份分支**：rebase / reset 前 `git branch ob-integration-sync-pre-rebase-<日期>`，确认一周无问题再删。

---

## 后续维护策略

### 加新 patch

1. 在 `production` 上提交（git config 已固定 `naughtyGitCat <psyduck007@outlook.com>`）
2. 如果想回馈某个上游 fork（zmix999 / oceanbase），cherry-pick 到 `fix/<topic>` 分支 PR 过去；合并后从 production 移除等价 commit 即可
3. 否则就留在 production，作为本 fork 的功能

### 持续从其他 fork 引入功能

```bash
# 例：从 zmix999 引入新功能
git fetch zmix999
git log --oneline production..zmix999/master    # 看 zmix999 有什么新东西
git cherry-pick <hash>                            # 挑想要的
```

### 不要做的事

❌ **不要 `git rebase upstream/master` 或 `git rebase zmix999/master` 整体换 base**。production 是 hanchuanchuan 下游 + 多源 cherry-pick 的形态，rebase 换 base 会丢失这个模型的语义（即使功能等价）。

✅ 想拉上游新东西就**单独 cherry-pick** 想要的 commit，保留 production 的混合 base 结构。

### 备份分支保留约定

任何会重写 production 历史的危险操作前（如 rebase / reset），先打备份分支：

```bash
git branch production-pre-<原因>-<日期>
```

确认无问题一周后删除。
