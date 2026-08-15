package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// ParseSize 认 1024、10k、5M、1G 这些写法。
// 用 1024 而不是 1000 做进制，因为分文件是为了塞进某个容量限制里，
// 那些限制向来按 1024 算。
func ParseSize(s string) (int64, error) {
	s = strings.TrimSpace(strings.ToUpper(s))
	if s == "" {
		return 0, errors.New("没给大小")
	}
	s = strings.TrimSuffix(s, "B")
	mult := int64(1)
	if s != "" {
		switch s[len(s)-1] {
		case 'K':
			mult, s = 1024, s[:len(s)-1]
		case 'M':
			mult, s = 1024*1024, s[:len(s)-1]
		case 'G':
			mult, s = 1024*1024*1024, s[:len(s)-1]
		case 'T':
			mult, s = 1024*1024*1024*1024, s[:len(s)-1]
		}
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("大小写法不对，试试 10M")
	}
	// 允许 1.5M 这种小数写法
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, fmt.Errorf("看不懂的大小: %q", s)
	}
	if f <= 0 {
		return 0, errors.New("大小得是正数")
	}
	n := int64(f * float64(mult))
	if n <= 0 {
		return 0, errors.New("算出来是 0，大小给太小了")
	}
	return n, nil
}

// FormatSize 反过来，把字节数说成人话
func FormatSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	units := []string{"K", "M", "G", "T", "P"}
	f := float64(n)
	i := -1
	for f >= unit && i < len(units)-1 {
		f /= unit
		i++
	}
	if f >= 100 { // 三位数就不要小数了，看着乱
		return fmt.Sprintf("%.0f %s", f, units[i])
	}
	return fmt.Sprintf("%.1f %s", f, units[i])
}

// maxParts 分片数上限。3 位补零最多 999 片，
// 超了位数就变 4 位，字符串排序会乱（.1000 排在 .999 前面），拼回来顺序就错了。
const maxParts = 999

// PartName 生成分片名：原名 + .001 这种。
// 固定 3 位补零，这样按文件名排序就等于按顺序排，
// 不补零的话 .10 会排在 .2 前面。
func PartName(base string, idx int) string {
	return fmt.Sprintf("%s.%03d", base, idx)
}

// SplitBySize 按字节切。返回每个分片的路径。
// 用固定缓冲区搬数据，多大的文件都不会把内存吃光。
func SplitBySize(src, outDir string, size int64) ([]string, error) {
	if size <= 0 {
		return nil, errors.New("分片大小得是正数")
	}
	f, err := os.Open(src)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, err
	}
	base := filepath.Join(outDir, filepath.Base(src))

	var parts []string
	buf := make([]byte, 32*1024)
	idx := 1
	for {
		if idx > maxParts {
			return parts, fmt.Errorf("分片超过 %d 个了，把 -size 调大点", maxParts)
		}
		name := PartName(base, idx)
		written, err := copyN(f, name, size, buf)
		if err != nil {
			return parts, err
		}
		if written == 0 {
			// 源文件正好被上一片切完，这片是空的，删掉别留个 0 字节文件
			os.Remove(name)
			break
		}
		parts = append(parts, name)
		if written < size {
			break // 没填满说明读到头了
		}
		idx++
	}
	if len(parts) == 0 {
		// 空文件也得产出一片，不然 join 回来会缺文件
		name := PartName(base, 1)
		if err := os.WriteFile(name, nil, 0o644); err != nil {
			return nil, err
		}
		parts = append(parts, name)
	}
	return parts, nil
}

// copyN 从 r 往 name 搬最多 limit 字节，返回实际搬了多少
func copyN(r io.Reader, name string, limit int64, buf []byte) (int64, error) {
	out, err := os.Create(name)
	if err != nil {
		return 0, err
	}
	defer out.Close()
	var total int64
	for total < limit {
		want := int64(len(buf))
		if rem := limit - total; rem < want {
			want = rem
		}
		n, rerr := r.Read(buf[:want])
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				return total, werr
			}
			total += int64(n)
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return total, rerr
		}
	}
	return total, nil
}

// SplitByLines 按行切，不会把一行切成两半。
// 保留原始行尾：源文件用 CRLF 就还是 CRLF，别偷偷改成 LF。
func SplitByLines(src, outDir string, lines int) ([]string, error) {
	if lines <= 0 {
		return nil, errors.New("行数得是正数")
	}
	f, err := os.Open(src)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, err
	}
	base := filepath.Join(outDir, filepath.Base(src))

	br := bufio.NewReaderSize(f, 64*1024)
	var parts []string
	idx, count := 1, 0
	var out *os.File
	closeCur := func() error {
		if out == nil {
			return nil
		}
		err := out.Close()
		out = nil
		return err
	}
	defer closeCur()

	for {
		// ReadString 会把换行符一起给我们，行尾原样保留
		line, rerr := br.ReadString('\n')
		if line != "" {
			if out == nil {
				// 检查放在真要新建文件的时候，不能放在 idx++ 之后：
				// 最后一片正好装满时 idx 会多加一次，那时并没有第 1000 片
				if idx > maxParts {
					return parts, fmt.Errorf("分片超过 %d 个了，把 -lines 调大点", maxParts)
				}
				name := PartName(base, idx)
				out, err = os.Create(name)
				if err != nil {
					return parts, err
				}
				parts = append(parts, name)
			}
			if _, err := out.WriteString(line); err != nil {
				return parts, err
			}
			count++
			if count >= lines {
				if err := closeCur(); err != nil {
					return parts, err
				}
				idx++
				count = 0
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return parts, rerr
		}
	}
	if err := closeCur(); err != nil {
		return parts, err
	}
	if len(parts) == 0 {
		name := PartName(base, 1)
		if err := os.WriteFile(name, nil, 0o644); err != nil {
			return nil, err
		}
		parts = append(parts, name)
	}
	return parts, nil
}

// Join 把分片拼回去。分片按文件名排序，靠的是 PartName 补过零。
func Join(parts []string, dst string) (int64, error) {
	if len(parts) == 0 {
		return 0, errors.New("没有分片可拼")
	}
	sorted := make([]string, len(parts))
	copy(sorted, parts)
	sort.Strings(sorted)

	out, err := os.Create(dst)
	if err != nil {
		return 0, err
	}
	defer out.Close()

	var total int64
	for _, p := range sorted {
		in, err := os.Open(p)
		if err != nil {
			return total, err
		}
		n, err := io.Copy(out, in)
		in.Close()
		total += n
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

// FindParts 找出某个前缀的所有分片，按顺序返回
func FindParts(prefix string) ([]string, error) {
	matches, err := filepath.Glob(prefix + ".[0-9][0-9][0-9]")
	if err != nil {
		return nil, err
	}
	if len(matches) == 0 {
		return nil, fmt.Errorf("没找到 %s.001 这样的分片", prefix)
	}
	sort.Strings(matches)
	return matches, nil
}

// Sum 算文件的 sha256，拼完了用来验证内容没变
func Sum(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
