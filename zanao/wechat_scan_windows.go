//go:build windows && (amd64 || arm64)

package zanao

import (
	"bytes"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

var (
	modKernel32 = syscall.NewLazyDLL("kernel32.dll")

	procCreateToolhelp32Snapshot = modKernel32.NewProc("CreateToolhelp32Snapshot")
	procProcess32FirstW          = modKernel32.NewProc("Process32FirstW")
	procProcess32NextW           = modKernel32.NewProc("Process32NextW")
	procOpenProcess              = modKernel32.NewProc("OpenProcess")
	procVirtualQueryEx           = modKernel32.NewProc("VirtualQueryEx")
	procReadProcessMemory        = modKernel32.NewProc("ReadProcessMemory")
	procCloseHandle              = modKernel32.NewProc("CloseHandle")
)

const (
	processQueryInformation = 0x0400
	processVMRead           = 0x0010
	memCommit               = 0x1000
	pageNoAccess            = 0x01
	pageGuard               = 0x100
	th32csSnapProcess       = 0x00000002
	invalidHandleValue      = ^uintptr(0)
	maxScanRegion           = 64 * 1024 * 1024
)

type processEntry32W struct {
	Size            uint32
	Usage           uint32
	ProcessID       uint32
	DefaultHeapID   uintptr
	ModuleID        uint32
	Threads         uint32
	ParentProcessID uint32
	PriClassBase    int32
	Flags           uint32
	ExeFile         [260]uint16
}

type memoryBasicInformation struct {
	BaseAddress       uintptr
	AllocationBase    uintptr
	AllocationProtect uint32
	PartitionID       uint16
	_                 uint16
	RegionSize        uintptr
	State             uint32
	Protect           uint32
	Type              uint32
	_                 uint32
}

var (
	weChatTokenPattern = []byte(`"user_token":"`)
	weChatAliasPattern = []byte(`"alias_name":"`)
)

func weChatAppExPIDs() []uint32 {
	snap, _, _ := procCreateToolhelp32Snapshot.Call(th32csSnapProcess, 0)
	if snap == 0 || snap == invalidHandleValue {
		return nil
	}
	defer procCloseHandle.Call(snap)

	var pe processEntry32W
	pe.Size = uint32(unsafe.Sizeof(pe))
	r, _, _ := procProcess32FirstW.Call(snap, uintptr(unsafe.Pointer(&pe)))
	var pids []uint32
	for r != 0 {
		name := syscall.UTF16ToString(pe.ExeFile[:])
		if strings.EqualFold(name, "WeChatAppEx.exe") {
			pids = append(pids, pe.ProcessID)
		}
		r, _, _ = procProcess32NextW.Call(snap, uintptr(unsafe.Pointer(&pe)))
	}
	return pids
}

// scanWeChatTokens 扫描本机微信小程序运行时进程，提取 /user/wxlogin 响应中的 user_token。
func scanWeChatTokens() []weChatMemoryToken {
	var out []weChatMemoryToken
	seen := map[string]bool{}
	for _, pid := range weChatAppExPIDs() {
		for _, tok := range scanPIDForWeChatTokens(pid) {
			if tok.Token == "" || seen[tok.Token] {
				continue
			}
			seen[tok.Token] = true
			out = append(out, tok)
		}
	}
	return out
}

func scanPIDForWeChatTokens(pid uint32) []weChatMemoryToken {
	h, _, _ := procOpenProcess.Call(processQueryInformation|processVMRead, 0, uintptr(pid))
	if h == 0 {
		return nil
	}
	defer procCloseHandle.Call(h)

	var out []weChatMemoryToken
	var mbi memoryBasicInformation
	addr := uintptr(0)
	for {
		r, _, _ := procVirtualQueryEx.Call(h, addr, uintptr(unsafe.Pointer(&mbi)), unsafe.Sizeof(mbi))
		if r == 0 {
			break
		}
		base := mbi.BaseAddress
		size := mbi.RegionSize
		if base == 0 && size == 0 {
			break
		}
		if mbi.State == memCommit && size > 0 && size <= maxScanRegion &&
			(mbi.Protect&(pageGuard|pageNoAccess)) == 0 {
			buf := make([]byte, int(size))
			var n uintptr
			ok, _, _ := procReadProcessMemory.Call(h, base, uintptr(unsafe.Pointer(&buf[0])), size, uintptr(unsafe.Pointer(&n)))
			if ok != 0 && n > 0 {
				out = append(out, extractWeChatTokens(buf[:n])...)
			}
			runtime.KeepAlive(buf)
		}
		next := base + size
		if next <= addr {
			break
		}
		addr = next
		if addr > 0x7fffffffffff {
			break
		}
	}
	return out
}

func extractWeChatTokens(data []byte) []weChatMemoryToken {
	var out []weChatMemoryToken
	start := 0
	for {
		idx := bytes.Index(data[start:], weChatTokenPattern)
		if idx < 0 {
			break
		}
		p := start + idx + len(weChatTokenPattern)
		end := p
		for end < len(data) {
			c := data[end]
			if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') ||
				c == '+' || c == '/' || c == '=' || c == '-' || c == '_' {
				end++
				continue
			}
			break
		}
		tok := string(data[p:end])
		if len(tok) >= 32 {
			alias := ""
			windowEnd := end + 1200
			if windowEnd > len(data) {
				windowEnd = len(data)
			}
			window := data[end:windowEnd]
			if ai := bytes.Index(window, weChatAliasPattern); ai >= 0 {
				ap := ai + len(weChatAliasPattern)
				ae := ap
				for ae < len(window) && window[ae] != '"' && window[ae] != '\\' && window[ae] != 0 {
					ae++
				}
				if ae > ap {
					alias = string(window[ap:ae])
				}
			}
			out = append(out, weChatMemoryToken{Token: tok, Alias: alias})
		}
		start = end
		if start >= len(data) {
			break
		}
	}
	return out
}
