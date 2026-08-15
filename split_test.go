package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTemp(t *testing.T, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestParseSize(t *testing.T) {
	cases := map[string]int64{
		"1024":  1024,
		"1k":    1024,
		"1K":    1024,
		"1KB":   1024,
		"1M":    1024 * 1024,
		"1G":    1024 * 1024 * 1024,
		"1.5M":  1024 * 1024 * 3 / 2,
		"10 M":  10 * 1024 * 1024,
		" 512 ": 512,
	}
	for in, want := range cases {
		got, err := ParseSize(in)
		if err != nil {
			t.Errorf("ParseSize(%q): %v", in, err)
			continue
		}
		if got != want {
			t.Errorf("ParseSize(%q) = %d，想要 %d", in, got, want)
		}
	}
	for _, s := range []string{"", "abc", "-5M", "0", "0M", "M", "1X5M"} {
		if _, err := ParseSize(s); err == nil {
			t.Errorf("%q 应该报错", s)
		}
	}
}

func TestFormatSize(t *testing.T) {
	cases := map[int64]string{
		0:                  "0 B",
		512:                "512 B",
		1024:               "1.0 K",
		1536:               "1.5 K",
		1024 * 1024:        "1.0 M",
		200 * 1024:         "200 K", // 三位数不带小数
		1024 * 1024 * 1024: "1.0 G",
	}
	for in, want := range cases {
		if got := FormatSize(in); got != want {
			t.Errorf("FormatSize(%d) = %q，想要 %q", in, got, want)
		}
	}
}

func TestPartNameSortable(t *testing.T) {
	// 补零的意义：字符串排序要等于数字排序
	names := []string{PartName("a", 10), PartName("a", 2), PartName("a", 1)}
	if names[0] != "a.010" || names[1] != "a.002" {
		t.Fatalf("命名不对: %v", names)
	}
	if !(names[2] < names[1] && names[1] < names[0]) {
		t.Errorf("字符串排序和数字顺序不一致: %v", names)
	}
}

func TestSplitBySizeRoundTrip(t *testing.T) {
	data := bytes.Repeat([]byte("0123456789"), 100) // 1000 字节
	src := writeTemp(t, "data.bin", data)
	dir := t.TempDir()

	parts, err := SplitBySize(src, dir, 300)
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 4 { // 300+300+300+100
		t.Fatalf("想要 4 片，得到 %d: %v", len(parts), parts)
	}
	// 前三片满，最后一片是零头
	for i, p := range parts {
		st, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		want := int64(300)
		if i == 3 {
			want = 100
		}
		if st.Size() != want {
			t.Errorf("第 %d 片 %d 字节，想要 %d", i+1, st.Size(), want)
		}
	}
	// 拼回来要一模一样
	joined := filepath.Join(dir, "rejoined.bin")
	if _, err := Join(parts, joined); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(joined)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, data) {
		t.Error("拼回来的内容和原文件不一致")
	}
}

// 文件大小正好是分片大小的整数倍时，不该多出一个 0 字节的尾片
func TestSplitBySizeExactMultiple(t *testing.T) {
	data := bytes.Repeat([]byte("x"), 600)
	src := writeTemp(t, "exact.bin", data)
	dir := t.TempDir()

	parts, err := SplitBySize(src, dir, 300)
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 2 {
		t.Fatalf("想要 2 片，得到 %d: %v", len(parts), parts)
	}
	// 确认磁盘上真没留下第 3 个文件
	if _, err := os.Stat(PartName(filepath.Join(dir, "exact.bin"), 3)); !os.IsNotExist(err) {
		t.Error("多出了一个空的第 3 片")
	}
}

func TestSplitBySizeBiggerThanFile(t *testing.T) {
	src := writeTemp(t, "small.bin", []byte("hello"))
	dir := t.TempDir()
	parts, err := SplitBySize(src, dir, 1024*1024)
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 1 {
		t.Fatalf("想要 1 片，得到 %d", len(parts))
	}
}

// 空文件也得产出一片，不然拼回来会缺文件
func TestSplitEmptyFile(t *testing.T) {
	src := writeTemp(t, "empty.bin", nil)
	dir := t.TempDir()
	parts, err := SplitBySize(src, dir, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 1 {
		t.Fatalf("空文件想要 1 片，得到 %d", len(parts))
	}
	st, _ := os.Stat(parts[0])
	if st.Size() != 0 {
		t.Errorf("那一片应该是 0 字节，得到 %d", st.Size())
	}
}

func TestSplitByLines(t *testing.T) {
	var b strings.Builder
	for i := 1; i <= 10; i++ {
		b.WriteString("line")
		b.WriteByte(byte('0' + i%10))
		b.WriteString("\n")
	}
	src := writeTemp(t, "data.txt", []byte(b.String()))
	dir := t.TempDir()

	parts, err := SplitByLines(src, dir, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 4 { // 3+3+3+1
		t.Fatalf("想要 4 片，得到 %d: %v", len(parts), parts)
	}
	for i, p := range parts {
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		n := strings.Count(string(data), "\n")
		want := 3
		if i == 3 {
			want = 1
		}
		if n != want {
			t.Errorf("第 %d 片 %d 行，想要 %d", i+1, n, want)
		}
	}
}

// 行数正好整除时不该多一个空片
func TestSplitByLinesExact(t *testing.T) {
	src := writeTemp(t, "exact.txt", []byte("a\nb\nc\nd\n"))
	dir := t.TempDir()
	parts, err := SplitByLines(src, dir, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 2 {
		t.Fatalf("想要 2 片，得到 %d: %v", len(parts), parts)
	}
}

// 最后一行没换行符也不能丢
func TestSplitByLinesNoTrailingNewline(t *testing.T) {
	src := writeTemp(t, "notrail.txt", []byte("a\nb\nc"))
	dir := t.TempDir()
	parts, err := SplitByLines(src, dir, 2)
	if err != nil {
		t.Fatal(err)
	}
	joined := filepath.Join(dir, "out.txt")
	if _, err := Join(parts, joined); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(joined)
	if string(got) != "a\nb\nc" {
		t.Errorf("拼回来 = %q，想要 %q", got, "a\nb\nc")
	}
}

// CRLF 行尾要原样保留，不能偷偷换成 LF
func TestSplitByLinesKeepsCRLF(t *testing.T) {
	orig := "a\r\nb\r\nc\r\n"
	src := writeTemp(t, "crlf.txt", []byte(orig))
	dir := t.TempDir()
	parts, err := SplitByLines(src, dir, 2)
	if err != nil {
		t.Fatal(err)
	}
	joined := filepath.Join(dir, "out.txt")
	if _, err := Join(parts, joined); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(joined)
	if string(got) != orig {
		t.Errorf("行尾被改了: %q", got)
	}
}

// 超长的单行不该被截断（bufio 默认 64K 行上限的经典坑）
func TestSplitByLinesLongLine(t *testing.T) {
	long := strings.Repeat("x", 200*1024)
	src := writeTemp(t, "long.txt", []byte(long+"\nshort\n"))
	dir := t.TempDir()
	parts, err := SplitByLines(src, dir, 1)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(parts[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(data) != len(long)+1 {
		t.Errorf("长行被截断了: %d 字节，想要 %d", len(data), len(long)+1)
	}
}

func TestSplitBadArgs(t *testing.T) {
	src := writeTemp(t, "x.bin", []byte("data"))
	dir := t.TempDir()
	if _, err := SplitBySize(src, dir, 0); err == nil {
		t.Error("size 为 0 应该报错")
	}
	if _, err := SplitByLines(src, dir, 0); err == nil {
		t.Error("lines 为 0 应该报错")
	}
	if _, err := SplitBySize(filepath.Join(dir, "nope"), dir, 100); err == nil {
		t.Error("源文件不存在应该报错")
	}
}

func TestFindParts(t *testing.T) {
	data := bytes.Repeat([]byte("y"), 500)
	dir := t.TempDir()
	src := filepath.Join(dir, "f.bin")
	if err := os.WriteFile(src, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := SplitBySize(src, dir, 100); err != nil {
		t.Fatal(err)
	}
	found, err := FindParts(src)
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 5 {
		t.Errorf("想要 5 片，找到 %d: %v", len(found), found)
	}
	if _, err := FindParts(filepath.Join(dir, "nothing")); err == nil {
		t.Error("找不到分片应该报错")
	}
}

func TestJoinEmpty(t *testing.T) {
	if _, err := Join(nil, filepath.Join(t.TempDir(), "x")); err == nil {
		t.Error("没有分片应该报错")
	}
}

// 乱序传进来也要按名字排好再拼
func TestJoinSortsParts(t *testing.T) {
	dir := t.TempDir()
	var parts []string
	for i, s := range []string{"aaa", "bbb", "ccc"} {
		p := PartName(filepath.Join(dir, "f.txt"), i+1)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
		parts = append(parts, p)
	}
	shuffled := []string{parts[2], parts[0], parts[1]}
	out := filepath.Join(dir, "joined.txt")
	if _, err := Join(shuffled, out); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(out)
	if string(got) != "aaabbbccc" {
		t.Errorf("拼出来 = %q，想要 aaabbbccc", got)
	}
}

func TestSum(t *testing.T) {
	src := writeTemp(t, "s.txt", []byte("hello"))
	got, err := Sum(src)
	if err != nil {
		t.Fatal(err)
	}
	// echo -n hello | sha256sum
	want := "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"
	if got != want {
		t.Errorf("Sum = %s，想要 %s", got, want)
	}
	if _, err := Sum(filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Error("文件不存在应该报错")
	}
}
