package metro

import (
	"image"
	"image/color"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

// IconKind enumerates Android Material Design flat monochrome icons.
type IconKind int

const (
	IconSync IconKind = iota
	IconRefresh
	IconAdd
	IconConnect
	IconDisconnect
	IconOverview
	IconKvm
	IconLogs
	IconComponents
	IconBrowser
	IconExport
	IconSave
	IconClear
	IconCancel
	IconBack
	IconPowerOn
	IconShutdown
	IconForceOff
	IconRestart
	IconPowerCycle
	IconBmc
	IconFolder
	IconFile
	IconHome
	IconArrowUp
	IconEye
	IconEyeOff
	IconCopy
	IconFilter
	IconKeyboard
	IconOpenInNew
	IconExpandMore
	IconCheck
	IconCheckMark
	IconEdit
	IconBom
	IconWarning
	IconInfo
	IconSend
)

var iconData = map[IconKind][]byte{
	IconSync:       icons.NotificationSync,
	IconRefresh:    icons.NavigationRefresh,
	IconAdd:        icons.ContentAdd,
	IconConnect:    icons.ActionDNS,
	IconDisconnect: icons.ActionExitToApp,
	IconOverview:   icons.ActionDashboard,
	IconKvm:        icons.HardwareDesktopWindows,
	IconLogs:       icons.ActionViewList,
	IconComponents: icons.HardwareMemory,
	IconBrowser:    icons.ActionSearch,
	IconExport:     icons.FileFileDownload,
	IconSave:       icons.ContentSave,
	IconClear:      icons.ActionDelete,
	IconCancel:     icons.NavigationClose,
	IconBack:       icons.NavigationArrowBack,
	IconPowerOn:    icons.ActionPowerSettingsNew,
	IconShutdown:   icons.ActionSettingsPower,
	IconForceOff:   icons.ActionHighlightOff,
	IconRestart:    icons.AVReplay,
	IconPowerCycle: icons.AVLoop,
	IconBmc:        icons.HardwareRouter,
	IconFolder:     icons.FileFolderOpen,
	IconFile:       icons.ActionDescription,
	IconHome:       icons.ActionHome,
	IconArrowUp:    icons.NavigationArrowUpward,
	IconEye:        icons.ActionVisibility,
	IconEyeOff:     icons.ActionVisibilityOff,
	IconCopy:       icons.ContentContentCopy,
	IconFilter:     icons.ContentFilterList,
	IconKeyboard:   icons.HardwareKeyboard,
	IconOpenInNew:  icons.ActionOpenInNew,
	IconExpandMore: icons.NavigationExpandMore,
	IconCheck:      icons.ActionCheckCircle,
	IconCheckMark:  icons.NavigationCheck,
	IconEdit:       icons.EditorModeEdit,
	IconBom:        icons.ActionAssignment,
	IconWarning:    icons.AlertWarning,
	IconInfo:       icons.ActionInfoOutline,
	IconSend:       icons.ActionLaunch,
}

var iconCache = make(map[IconKind]*widget.Icon, len(iconData))

func getIcon(kind IconKind) *widget.Icon {
	if ic, ok := iconCache[kind]; ok {
		return ic
	}
	raw, ok := iconData[kind]
	if !ok {
		return nil
	}
	ic, err := widget.NewIcon(raw)
	if err != nil {
		return nil
	}
	iconCache[kind] = ic
	return ic
}

// DrawIcon draws a flat monochrome Android Material Design icon inside a sizePx x sizePx box.
func DrawIcon(gtx layout.Context, kind IconKind, sizePx int, col color.NRGBA) layout.Dimensions {
	if sizePx <= 0 {
		return layout.Dimensions{}
	}
	ic := getIcon(kind)
	if ic == nil {
		return layout.Dimensions{Size: image.Pt(sizePx, sizePx)}
	}
	cgtx := gtx
	cgtx.Constraints = layout.Exact(image.Pt(sizePx, sizePx))
	defer op.Offset(image.Point{}).Push(cgtx.Ops).Pop()
	return ic.Layout(cgtx, col)
}
