package main

import (
	"bytes"
	"debug/elf"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// mustWrite 按小端字节序把结构体写进缓冲区。
func mustWrite(t *testing.T, buf *bytes.Buffer, v any) {
	t.Helper()
	if err := binary.Write(buf, binary.LittleEndian, v); err != nil {
		t.Fatal(err)
	}
}

// buildELF 在内存里构造一个最小的 64 位 Linux 程序文件，不依赖外部程序和网络。
// interp 为 true 时加上动态加载器（PT_INTERP）；needed 不为空时加上 .dynstr、.dynamic 两个段，
// 在里面写入 DT_NEEDED 依赖库。
func buildELF(t *testing.T, interp bool, needed []string) []byte {
	t.Helper()
	const ehsize = 64
	const phentsize = 56
	const shentsize = 64
	nprog := 1
	if interp {
		nprog++
	}
	// 数据区紧跟在文件头和程序头后面。
	dataOff := ehsize + phentsize*nprog
	var data bytes.Buffer
	interpPath := "/lib/ld-fake.so.1\x00"
	interpOff := dataOff
	if interp {
		data.WriteString(interpPath)
	}
	var shdrs []elf.Section64
	if len(needed) > 0 {
		dynstrOff := dataOff + data.Len()
		dynstr := []byte{0}
		var offsets []uint64
		for _, lib := range needed {
			offsets = append(offsets, uint64(len(dynstr)))
			dynstr = append(dynstr, lib...)
			dynstr = append(dynstr, 0)
		}
		data.Write(dynstr)
		for data.Len()%8 != 0 {
			data.WriteByte(0)
		}
		dynOff := dataOff + data.Len()
		for _, o := range offsets {
			mustWrite(t, &data, &elf.Dyn64{Tag: int64(elf.DT_NEEDED), Val: o})
		}
		mustWrite(t, &data, &elf.Dyn64{Tag: int64(elf.DT_NULL)})
		dynSize := 16 * (len(offsets) + 1)
		shstrOff := dataOff + data.Len()
		shstr := []byte{0}
		name := func(s string) uint32 {
			off := uint32(len(shstr))
			shstr = append(shstr, s...)
			shstr = append(shstr, 0)
			return off
		}
		nDynstr := name(".dynstr")
		nDynamic := name(".dynamic")
		nShstr := name(".shstrtab")
		data.Write(shstr)
		shdrs = []elf.Section64{
			{},
			{Name: nDynstr, Type: uint32(elf.SHT_STRTAB), Off: uint64(dynstrOff), Size: uint64(len(dynstr)), Addralign: 1},
			{Name: nDynamic, Type: uint32(elf.SHT_DYNAMIC), Off: uint64(dynOff), Size: uint64(dynSize), Link: 1, Addralign: 8, Entsize: 16},
			{Name: nShstr, Type: uint32(elf.SHT_STRTAB), Off: uint64(shstrOff), Size: uint64(len(shstr)), Addralign: 1},
		}
	}
	for data.Len()%8 != 0 {
		data.WriteByte(0)
	}

	var hdr elf.Header64
	copy(hdr.Ident[:], elf.ELFMAG)
	hdr.Ident[elf.EI_CLASS] = byte(elf.ELFCLASS64)
	hdr.Ident[elf.EI_DATA] = byte(elf.ELFDATA2LSB)
	hdr.Ident[elf.EI_VERSION] = byte(elf.EV_CURRENT)
	hdr.Type = uint16(elf.ET_EXEC)
	hdr.Machine = uint16(elf.EM_X86_64)
	hdr.Version = uint32(elf.EV_CURRENT)
	hdr.Phoff = ehsize
	hdr.Ehsize = ehsize
	hdr.Phentsize = phentsize
	hdr.Phnum = uint16(nprog)
	if len(shdrs) > 0 {
		hdr.Shoff = uint64(dataOff + data.Len())
		hdr.Shentsize = shentsize
		hdr.Shnum = uint16(len(shdrs))
		hdr.Shstrndx = uint16(len(shdrs) - 1)
	}

	var buf bytes.Buffer
	mustWrite(t, &buf, &hdr)
	mustWrite(t, &buf, &elf.Prog64{Type: uint32(elf.PT_LOAD), Flags: uint32(elf.PF_R | elf.PF_X), Align: 0x1000})
	if interp {
		size := uint64(len(interpPath))
		mustWrite(t, &buf, &elf.Prog64{Type: uint32(elf.PT_INTERP), Flags: uint32(elf.PF_R), Off: uint64(interpOff), Filesz: size, Memsz: size, Align: 1})
	}
	buf.Write(data.Bytes())
	for i := range shdrs {
		mustWrite(t, &buf, &shdrs[i])
	}
	return buf.Bytes()
}

// writeTemp 把内容写进临时文件并返回路径。
func writeTemp(t *testing.T, name string, content []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, content, 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestStaticProgramPasses(t *testing.T) {
	problems, err := checkFile(writeTemp(t, "static", buildELF(t, false, nil)))
	if err != nil {
		t.Fatalf("构造的静态程序应该能被读取：%v", err)
	}
	if len(problems) != 0 {
		t.Fatalf("静态程序不应该有问题，实际：%v", problems)
	}
}

func TestInterpreterIsReported(t *testing.T) {
	problems, err := checkFile(writeTemp(t, "dynamic", buildELF(t, true, nil)))
	if err != nil {
		t.Fatalf("构造的程序应该能被读取：%v", err)
	}
	if len(problems) != 1 || !strings.Contains(problems[0], "PT_INTERP") {
		t.Fatalf("应该报告 PT_INTERP，实际：%v", problems)
	}
}

func TestNeededLibrariesAreReported(t *testing.T) {
	problems, err := checkFile(writeTemp(t, "needed", buildELF(t, false, []string{"libc.so.6", "libpthread.so.0"})))
	if err != nil {
		t.Fatalf("构造的程序应该能被读取：%v", err)
	}
	if len(problems) != 2 || !strings.Contains(problems[0], "libc.so.6") || !strings.Contains(problems[1], "libpthread.so.0") {
		t.Fatalf("应该报告两个 DT_NEEDED 依赖库，实际：%v", problems)
	}
}

func TestNotELF(t *testing.T) {
	if _, err := checkFile(writeTemp(t, "text", []byte("这不是程序文件"))); err == nil {
		t.Fatal("不是 ELF 格式的文件应该报错")
	}
}

func TestEvaluate(t *testing.T) {
	if got := evaluate([]elf.ProgType{elf.PT_LOAD, elf.PT_NOTE}, nil); len(got) != 0 {
		t.Errorf("只有 PT_LOAD、PT_NOTE 时不应该有问题，实际：%v", got)
	}
	if got := evaluate([]elf.ProgType{elf.PT_INTERP, elf.PT_INTERP}, []string{"libm.so.6"}); len(got) != 2 {
		t.Errorf("应该报告 1 个加载器问题和 1 个依赖库问题，实际：%v", got)
	}
}

func TestRun(t *testing.T) {
	static := writeTemp(t, "static", buildELF(t, false, nil))
	dynamic := writeTemp(t, "dynamic", buildELF(t, true, []string{"libc.so.6"}))
	var out bytes.Buffer
	if code := run([]string{static}, &out); code != 0 {
		t.Fatalf("静态程序应该通过，输出：\n%s", out.String())
	}
	if !strings.Contains(out.String(), "检查通过") {
		t.Errorf("通过时应该打印中文说明，实际：\n%s", out.String())
	}
	out.Reset()
	if code := run([]string{static, dynamic}, &out); code != 1 {
		t.Fatalf("有动态链接程序时应该不通过，输出：\n%s", out.String())
	}
	if !strings.Contains(out.String(), "静态链接检查不通过") || !strings.Contains(out.String(), "CGO_ENABLED=0") {
		t.Errorf("不通过时应该打印中文原因和处理办法，实际：\n%s", out.String())
	}
	out.Reset()
	if code := run([]string{filepath.Join(t.TempDir(), "missing")}, &out); code != 1 {
		t.Fatalf("文件不存在时应该不通过")
	}
}
