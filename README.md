# go-filesplit

一个 800M 的日志要发给同事，微信不让传，网盘要登录，最后靠 7-Zip 分卷压缩，对方还得装 7-Zip 才能解开。

其实就是切开再拼回去而已：

```bash
filesplit -size 50M big.log     # 切
filesplit -join big.log         # 拼
```

拼回来的文件和原来的字节完全一致，`-verify` 会顺手算 sha256 给你确认。

## 用法

```bash
filesplit -size 10M big.log         # 按大小切
filesplit -size 1.5G huge.iso       # 小数也认
filesplit -lines 1000 big.csv       # 按行切，不会把一行劈成两半
filesplit -size 10M -o parts/ x.log # 分片放指定目录
filesplit -join big.log             # 找 big.log.001 开始的分片拼回来
filesplit -join big.log -to new.log # 拼到别的名字
filesplit -size 10M -verify big.log # 切完自己校验一遍
```

分片名是 `原名.001`、`原名.002` 这样。

## 关于那些细节

**分片编号补零。** 不补零的话 `.10` 会排在 `.2` 前面，`sort` 一排顺序就乱了，拼出来的文件直接废掉。补三位零最多 999 片，超了会明确报错让你把 `-size` 调大，不会闷头生成 4 位编号把排序搞坏。

**整数倍不留空片。** 600 字节按 300 切是 2 片，不是 2 片加一个 0 字节的尾巴。

**按行切保留原始行尾。** 源文件是 CRLF 就还是 CRLF，用 `ReadString('\n')` 把换行符原样带过去，不做任何转换。最后一行没换行符也不会给你补一个。

**超长行不会被截断。** 用的是带缓冲的 reader 而不是 `Scanner`，后者默认 64K 行上限，一行 JSON 日志超了就悄悄截断——这坑很多人踩过。

**拼的时候防覆盖。** 目标文件名和某个分片重名会直接报错，不然第一片被覆盖了就真找不回来了。

内存占用是固定的 32K 缓冲，切多大的文件都不会爆。

## 当库用

`SplitBySize(src, dir, bytes)` / `SplitByLines(src, dir, n)` 返回分片路径列表，`Join(parts, dst)` 拼回去（内部会先排序），`FindParts(prefix)` 按前缀找分片，`ParseSize("10M")` / `FormatSize(n)` 处理大小的读写，`Sum(path)` 算 sha256。

MIT License。
