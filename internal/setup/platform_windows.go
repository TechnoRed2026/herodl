package setup

import (
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	binName  = "herodl.exe"
	fontsKey = `SOFTWARE\Microsoft\Windows NT\CurrentVersion\Fonts`
)

func localAppData(home string) string {
	if dir := os.Getenv("LOCALAPPDATA"); dir != "" {
		return dir
	}
	return filepath.Join(home, "AppData", "Local")
}

func dataDir(home string) string { return filepath.Join(localAppData(home), "HeroDL") }
func binDir(home string) string  { return filepath.Join(localAppData(home), "Programs", "HeroDL") }

func fontDir(home string) string {
	return filepath.Join(localAppData(home), "Microsoft", "Windows", "Fonts")
}

func fontDirs(home string) []string {
	return []string{fontDir(home), filepath.Join(os.Getenv("WINDIR"), "Fonts")}
}

func registeredNames() []string {
	var names []string
	for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		key, err := registry.OpenKey(root, fontsKey, registry.QUERY_VALUE)
		if err == nil {
			values, _ := key.ReadValueNames(-1)
			key.Close()
			names = append(names, values...)
		}
	}
	return names
}

func broadcast(msg uintptr, param *uint16) {
	send := windows.NewLazySystemDLL("user32.dll").NewProc("SendMessageTimeoutW")
	var result uintptr
	// HWND_BROADCAST, SMTO_ABORTIFHUNG
	send.Call(0xffff, msg, 0, uintptr(unsafe.Pointer(param)), 2, 2000, uintptr(unsafe.Pointer(&result)))
}

func register(files []string) error {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, fontsKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	add := windows.NewLazySystemDLL("gdi32.dll").NewProc("AddFontResourceW")
	for _, name := range files {
		ext := filepath.Ext(name)
		kind := " (TrueType)"
		if strings.EqualFold(ext, ".otf") {
			kind = " (OpenType)"
		}
		if err := key.SetStringValue(strings.TrimSuffix(filepath.Base(name), ext)+kind, name); err != nil {
			return err
		}
		p, err := windows.UTF16PtrFromString(name)
		if err != nil {
			return err
		}
		add.Call(uintptr(unsafe.Pointer(p)))
	}
	broadcast(0x001d, nil) // WM_FONTCHANGE
	return nil
}

func addToPath(_, dir string) (bool, error) {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, `Environment`, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return false, err
	}
	defer key.Close()
	path, kind, err := key.GetStringValue("Path")
	if err != nil && err != registry.ErrNotExist {
		return false, err
	}
	for _, entry := range filepath.SplitList(path) {
		if expanded, err := registry.ExpandString(entry); err == nil {
			entry = expanded
		}
		if strings.EqualFold(filepath.Clean(entry), dir) {
			return false, nil
		}
	}
	if path != "" && !strings.HasSuffix(path, ";") {
		path += ";"
	}
	if kind == registry.SZ {
		err = key.SetStringValue("Path", path+dir)
	} else {
		err = key.SetExpandStringValue("Path", path+dir)
	}
	if err != nil {
		return false, err
	}
	env, _ := windows.UTF16PtrFromString("Environment")
	broadcast(0x001a, env) // WM_SETTINGCHANGE
	return true, nil
}
