//go:build windows

package daemon

import (
	"context"
	"log"
	"strconv"
	"time"

	"switchd/internal/ime"
)

// warnMissingEnglishKeyboard checks once per start that the user's input
// method list contains an English layout (primary language 0x09): the
// en/zh switching model needs a second language to switch to. A machine
// whose list only holds Microsoft Pinyin (toggling EN/CN with Shift inside
// the IME) is common and cannot work until 英语(美国) is added.
func warnMissingEnglishKeyboard(backend ime.Backend) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	sources, err := backend.ListEnabled(ctx)
	if err != nil {
		return
	}
	for _, s := range sources {
		if id, err := strconv.ParseUint(s.ID, 16, 32); err == nil && uint32(id)&0x3FF == 0x009 {
			return
		}
	}
	log.Printf("warn: 未检测到英文键盘（输入法列表里没有英语布局）。请在 Windows 设置 → 时间和语言 → 语言和区域 添加「英语(美国)」，否则无法切到英文。")
}
