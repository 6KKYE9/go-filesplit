package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
)

func main() {
	size := flag.String("size", "", "按大小切，如 10M、1.5G")
	lines := flag.Int("lines", 0, "按行数切")
	out := flag.String("o", ".", "分片放哪个目录")
	join := flag.String("join", "", "把分片拼回来，给分片名前缀")
	dst := flag.String("to", "", "拼回来存成哪个文件，默认用前缀本身")
	verify := flag.Bool("verify", false, "切完顺手拼一份校验，确认内容一致")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "用法:")
		fmt.Fprintln(os.Stderr, "  filesplit -size 10M big.log")
		fmt.Fprintln(os.Stderr, "  filesplit -lines 1000 big.csv")
		fmt.Fprintln(os.Stderr, "  filesplit -join big.log")
		flag.PrintDefaults()
	}
	flag.Parse()

	if *join != "" {
		if err := doJoin(*join, *dst); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	if flag.NArg() != 1 {
		flag.Usage()
		os.Exit(2)
	}
	src := flag.Arg(0)

	if (*size == "") == (*lines == 0) {
		fmt.Fprintln(os.Stderr, "-size 和 -lines 得给一个，也只能给一个")
		os.Exit(2)
	}

	var parts []string
	var err error
	if *size != "" {
		n, perr := ParseSize(*size)
		if perr != nil {
			fmt.Fprintln(os.Stderr, perr)
			os.Exit(1)
		}
		parts, err = SplitBySize(src, *out, n)
	} else {
		parts, err = SplitByLines(src, *out, *lines)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	for _, p := range parts {
		st, err := os.Stat(p)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Printf("%s  %s\n", p, FormatSize(st.Size()))
	}
	fmt.Printf("共 %d 片\n", len(parts))

	if *verify {
		if err := doVerify(src, parts); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println("校验通过，拼回来和原文件一模一样")
	}
}

func doJoin(prefix, dst string) error {
	parts, err := FindParts(prefix)
	if err != nil {
		return err
	}
	if dst == "" {
		dst = prefix
	}
	// 目标和分片同名会把第一片覆盖掉，那就没救了
	for _, p := range parts {
		if p == dst {
			return fmt.Errorf("目标文件 %s 和分片重名，用 -to 换个名字", dst)
		}
	}
	n, err := Join(parts, dst)
	if err != nil {
		return err
	}
	fmt.Printf("%s  %s（%d 片拼成）\n", dst, FormatSize(n), len(parts))
	return nil
}

// doVerify 拼到临时文件再比 sha256，比完就删
func doVerify(src string, parts []string) error {
	tmp := filepath.Join(os.TempDir(), "filesplit-verify-"+filepath.Base(src))
	if _, err := Join(parts, tmp); err != nil {
		return err
	}
	defer os.Remove(tmp)

	a, err := Sum(src)
	if err != nil {
		return err
	}
	b, err := Sum(tmp)
	if err != nil {
		return err
	}
	if a != b {
		return fmt.Errorf("校验不过！原文件 %s，拼回来 %s", a[:16], b[:16])
	}
	return nil
}
