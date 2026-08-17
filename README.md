# gold-tradein —— 金店以旧换新报价与台账工具

一个面向金店门店的命令行工具。读取门店当日导出的换购明细文件，逐笔按当日挂牌金价
计算报价，拦截不符合准入规则的单据，并以幂等方式把已报价单据同步进门店黄金台账。

## 用途

店员每天拿到一份 CSV 形式的「以旧换新明细」，配合一份当日挂牌价 JSON，即可：

- 逐笔计算 `旧金折价` 与 `应补差价`，按门店输出报价明细与汇总；
- 拦截成色过低、新金克重越限的单据（业务拦截，不计入台账）；
- 对挂牌价缺失、已过当日锁价时段、数据不全的单据跳过并逐条给出原因（异常，
  非零退出码），店员修正后重跑，其余正常单据照常入账；
- 重复执行同一批明细得到完全一致的结果，已入账单据不会被重复记账。

## 报价规则

```
旧金折价 = 旧金克重 × 成色 × (1 - 损耗率) × 当日回收价/克
新金金价 = 新金克重 × 新金价/克
工费     = 新金克重 × 工费/克
应补差价 = 新金金价 + 工费 - 旧金折价      （>0 顾客补款，<0 门店退款）
```

## 拦截规则

| 情形 | 处理 | 退出码 |
| --- | --- | --- |
| 成色低于准入门槛 | 业务拦截，不计入台账 | 0 |
| 新金克重 > 旧金克重 × 补偿上限比例 | 业务拦截，不计入台账 | 0 |
| 挂牌价缺失 | 异常跳过，逐条给原因 | 2 |
| 已过当日锁价时段 | 异常跳过，逐条给原因 | 2 |
| 数据不全 / 重复单据号 | 异常跳过，逐条给原因 | 2 |

退出码：`0` 全部正常（含业务拦截，无异常）；`2` 存在异常单据，修正后重跑；
`1` 用法或致命错误。

## 启动方式

需要 Go 1.26。在本目录直接构建：

```sh
go build -o gold-tradein ./cmd/gold-tradein
./gold-tradein --help
```

## 主要命令

```sh
# 报价并同步台账（幂等）
gold-tradein quote \
  --input examples/trades.csv \
  --price examples/prices.json \
  --config config.sample.json \
  --ledger ledger.json \
  --format text          # text | json，默认 text

# 只看某个门店
gold-tradein quote --input examples/trades.csv --price examples/prices.json --store S001

# 从标准输入读明细，输出 JSON
cat examples/trades.csv | gold-tradein quote --input - --price examples/prices.json --format json

# 查看台账状态
gold-tradein ledger list --ledger ledger.json   # 表格
gold-tradein ledger show  --ledger ledger.json   # JSON

# 版本
gold-tradein version
```

### 子命令与参数（quote）

| 参数 | 说明 |
| --- | --- |
| `--input` | 换购明细 CSV 文件路径，`-` 表示标准输入（必填） |
| `--price` | 当日挂牌价 JSON 文件（必填） |
| `--config` | 业务阈值 JSON，可选，缺省用内置默认 |
| `--ledger` | 台账状态文件，可选；省略则仅报价不入账 |
| `--store` | 只处理指定门店，可选 |
| `--format` | 输出格式 `text`（默认）或 `json` |
| `--output` | 输出文件，`-` 表示标准输出（默认） |

## 输入格式

**换购明细 CSV**（首行为表头，列名不区分大小写）：

```
store_id,txn_id,customer,old_weight,old_purity,loss_rate,new_weight,txn_time
S001,T001,张三,12.5,0.999,0.05,15.0,2026-08-17 14:30
```

- `customer`、`loss_rate` 可省略；省略 `loss_rate` 时使用配置中的默认损耗率。
- `txn_time` 格式 `2006-01-02 15:04`，用于核对当日锁价时段。

**挂牌价 JSON**：

```json
{
  "prices": [
    {
      "store_id": "S001",
      "price_date": "2026-08-17",
      "recycle_price_per_gram": 550.00,
      "new_gold_price_per_gram": 680.00,
      "labor_fee_per_gram": 30.00,
      "lock_start": "09:00",
      "lock_end": "15:00"
    }
  ]
}
```

## 输出格式

JSON 输出按门店分组，含逐笔明细与汇总，内容仅取决于输入批次，重复执行字节一致：

```json
{
  "batch_id": "a1b2c3d4",
  "stores": [
    {
      "store_id": "S001",
      "price_date": "2026-08-17",
      "summary": { "total": 5, "accepted": 3, "rejected": 1, "skipped": 1,
                   "total_payable": 12345.67, "total_old_discount": 9876.54 },
      "items": [ { "txn_id": "T001", "status": "accepted",
                   "quote": { "old_discount": 6524.44, "new_gold_price": 10200.00,
                              "labor_fee": 450.00, "payable": 4125.56 },
                   "reason": "" } ]
    }
  ]
}
```

## 幂等与失败恢复

- 台账以单据号为主键去重：同一单据重复执行不会重复记账。
- 报价结果只由输入批次决定，与台账当前状态无关，因此重复执行输出完全一致。
- 台账写入采用「临时文件 + 原子改名」，写入失败会回滚内存状态，崩溃不会留下半写文件。
- 出现异常单据时其余正常单据照常入账并以退出码 `2` 结束；修正源数据后重跑即可。

## 测试方法

```sh
go fmt ./...
go mod tidy
go mod verify
go list -mod=readonly -m all
go build ./...
go test -timeout=120s -count=1 ./...
```

测试覆盖正常路径、错误路径、状态迁移（未入账→入账→幂等）、并发记账、取消行为与失败恢复，
且不依赖任何外部服务。

## Docker

构建镜像（默认 linux/amd64）：

```sh
docker build -t gold-tradein:1.0.0 .
```

构建多架构（amd64 + arm64）：

```sh
docker buildx build --platform linux/amd64,linux/arm64 -t gold-tradein:1.0.0 --load .
```

运行（挂载明细、挂牌价与台账文件）：

```sh
docker run --rm \
  -v "$PWD/examples:/data" \
  -v "$PWD/ledger.json:/ledger.json" \
  gold-tradein:1.0.0 \
  quote --input /data/trades.csv --price /data/prices.json \
        --config /data/config.sample.json --ledger /ledger.json --format text
```

最终镜像基于 `scratch`，只保留可执行文件并设为入口点，无端口暴露。
