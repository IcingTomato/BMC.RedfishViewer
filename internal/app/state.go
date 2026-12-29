package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"gioui.org/io/key"
	"gioui.org/op/paint"
	"gioui.org/widget"

	"github.com/IcingTomato/BMC.RedfishViewer/internal/config"
	"github.com/IcingTomato/BMC.RedfishViewer/internal/export"
	"github.com/IcingTomato/BMC.RedfishViewer/internal/kvm"
	"github.com/IcingTomato/BMC.RedfishViewer/internal/platform"
	"github.com/IcingTomato/BMC.RedfishViewer/internal/redfish"
	"github.com/IcingTomato/BMC.RedfishViewer/internal/ui/metro"
)

// Page identifies one of the 7 application views.
type Page int

const (
	PageConnect Page = iota
	PageOverview
	PageKvm
	PageLogs
	PageComponents
	PageBrowser
	PageBOM
)

type confirmState struct {
	open        bool
	title       string
	message     string
	target      string
	primaryText string
	danger      bool
	onConfirm   func()
}

type powerAction struct {
	resetType string
	label     string
	icon      metro.IconKind
	desc      string
	btn       widget.Clickable
}

// App owns all application state, background tasks, and UI widgets.
// All mutations from background goroutines are guarded by mu, and invalidate() wakes Gio.
type App struct {
	mu         sync.Mutex
	uiMu       sync.Mutex
	uiQueue    []func()
	session    *redfish.AppSession
	invalidate func()
	theme      *metro.Theme

	activePage Page

	// Windows 8 Metro entrance & progress animations
	pageAnim   metro.Transition
	detailAnim metro.Transition
	appBarAnim metro.Transition
	modalAnim  metro.Transition
	filterAnim metro.Transition

	// Navigation buttons (left rail)
	navBtns [7]widget.Clickable
	// Left rail host list
	hostList  widget.List
	hostBtns  []widget.Clickable
	railBack  widget.Clickable
	aboutBtn  widget.Clickable
	copyToast string

	// Global overlays
	confirm       confirmState
	confirmCancel widget.Clickable
	confirmOK     widget.Clickable
	fileBrowser   fileBrowserState

	// Connect page state
	connCancel        context.CancelFunc
	connBusy          bool
	connStatus        string
	connErr           string
	connProgress      string
	connHostEd        widget.Editor
	connUserEd        widget.Editor
	connPassEd        widget.Editor
	connPortEd        widget.Editor
	connTimeoutEd     widget.Editor
	connRetriesEd     widget.Editor
	connWorkersEd     widget.Editor
	connCAEd          widget.Editor
	connCredEd        widget.Editor
	connScheme           string
	connAuthMode         string
	connInsecure         widget.Bool
	connUseProxy         widget.Bool
	connRevealPass       bool
	connRevealBtn        widget.Clickable
	connSchemeBtn        widget.Clickable
	connAuthBtn          widget.Clickable
	connPickCredBtn      widget.Clickable
	connClearCredBtn     widget.Clickable
	connPickCABtn        widget.Clickable
	connClearCABtn       widget.Clickable
	connConnectBtn       widget.Clickable
	connHeaderConnectBtn widget.Clickable
	connCancelBtn        widget.Clickable
	connDisconnectBtn    widget.Clickable
	connRetryInsecureBtn widget.Clickable
	connFormList         widget.List
	connResultList       widget.List
	connResultBtns       []widget.Clickable
	connSelectedHostIdx  int

	// Overview page state
	ovCancel        context.CancelFunc
	ovBusy          bool
	ovStatus        string
	ovErr           string
	ovReadErrors    []string
	ovHost          string
	ovRootRes       *redfish.Resource
	ovOwners        []redfish.OwnerResource
	ovPowerTarget    string
	ovBmcTarget      string
	ovHgxBmcTarget   string
	ovSelectedIdx    int // 0=Service Root, 1..len(owners)=owners[i-1]
	ovPowerActions   []powerAction
	ovBmcResetBtn    widget.Clickable
	ovHgxBmcResetBtn widget.Clickable
	ovRefreshBtn    widget.Clickable
	ovCancelBtn     widget.Clickable
	ovExportTxtBtn  widget.Clickable
	ovExportJSONBtn widget.Clickable
	ovOpenResBtn    widget.Clickable
	ovCardBtns      []widget.Clickable
	ovScrollList    widget.List

	// KVM page state
	kvmClient       *kvm.Client
	kvmHost         string
	kvmStatus       string
	kvmLastSeq      uint64
	kvmImageOp      paint.ImageOp
	kvmImageSeq     uint64
	kvmFocused      bool
	kvmMouseButtons byte
	kvmMouseX       uint16
	kvmMouseY       uint16
	kvmHasMouse     bool
	kvmLastMouse    time.Time
	kvmWheelAccum   float32
	kvmReconnectBtn widget.Clickable
	kvmCADBtn       widget.Clickable
	kvmDisconnBtn   widget.Clickable
	kvmFocusTag     struct{}

	// Log Center page state
	logCancel          context.CancelFunc
	logBusy            bool
	logStatus          string
	logProgress        string
	logErr             string
	logReadErrors      []string
	logHost            string
	logMode            int // 0=sel, 1=hgx, 2=all
	logServices        []redfish.LogService
	logSelectedSvc     string
	logAllRecords      []redfish.LogRecord
	logFiltered        []redfish.LogRecord
	logSelectedIdx     int
	logFilterExpanded  bool
	logSearchOpen      bool
	logSearchToggleBtn widget.Clickable
	logSeverity        string
	logExactDateEd     widget.Editor
	logExactTimeEd     widget.Editor
	logStartDateEd     widget.Editor
	logStartTimeEd     widget.Editor
	logEndDateEd       widget.Editor
	logEndTimeEd       widget.Editor
	logDurationEd      widget.Editor
	logLimitEd         widget.Editor
	logSearchEd        widget.Editor
	logRawEd           widget.Editor
	logRawForIdx       int
	logModeMenuOpen    bool
	logModeMenuBtn     widget.Clickable
	logModeBtns        [3]widget.Clickable
	logSvcMenuOpen     bool
	logSvcBtn          widget.Clickable
	logSvcAutoBtn      widget.Clickable
	logSvcOptBtns      []widget.Clickable
	logSvcCycleIdx     int
	logSevMenuOpen     bool
	logSevBtn          widget.Clickable
	logSevOptBtns      [7]widget.Clickable
	logFilterToggleBtn widget.Clickable
	logQueryBtn        widget.Clickable
	logHeaderQueryBtn  widget.Clickable
	logClearFiltersBtn widget.Clickable
	logRefreshBtn      widget.Clickable
	logCancelBtn       widget.Clickable
	logExportTxtBtn    widget.Clickable
	logExportJSONBtn   widget.Clickable
	logOpenResBtn      widget.Clickable
	logCopyJSONBtn     widget.Clickable
	logList            widget.List
	logRowBtns         []widget.Clickable
	logDetailList      widget.List

	// Components page state
	cmpCancel        context.CancelFunc
	cmpBusy          bool
	cmpStatus        string
	cmpErr           string
	cmpReadErrors    []string
	cmpHost          string
	cmpSelectedCat   int
	cmpSearchOpen    bool
	cmpSearchToggle  widget.Clickable
	cmpCatMenuOpen   bool
	cmpCatMenuBtn    widget.Clickable
	cmpHeaderCatBtn  widget.Clickable
	cmpAllItems      []redfish.ComponentItem
	cmpFiltered      []redfish.ComponentItem
	cmpSelectedIdx   int
	cmpSearchEd      widget.Editor
	cmpLimitEd       widget.Editor
	cmpRawEd         widget.Editor
	cmpMetricsEd     widget.Editor
	cmpRawForIdx     int
	cmpCatList       widget.List
	cmpCatBtns       []widget.Clickable
	cmpItemList      widget.List
	cmpItemBtns      []widget.Clickable
	cmpDetailList    widget.List
	cmpRefreshBtn    widget.Clickable
	cmpCancelBtn     widget.Clickable
	cmpExportTxtBtn  widget.Clickable
	cmpExportJSONBtn widget.Clickable
	cmpOpenResBtn    widget.Clickable
	cmpCopyJSONBtn   widget.Clickable

	// Resource Browser page state
	brCancel        context.CancelFunc
	brBusy          bool
	brStatus        string
	brErr           string
	brHost          string
	brHistory       []string
	brResource      *redfish.Resource
	brTitle         string
	brURL           string
	brHTTPStatus    string
	brAllow         string
	brProps         []redfish.PropertyRow
	brLinks         []browserLink
	brClearTarget   string
	brTab           int // 0=properties, 1=raw JSON
	brPathEd        widget.Editor
	brRawEd         widget.Editor
	brBackBtn       widget.Clickable
	brRefreshBtn    widget.Clickable
	brOpenBtn       widget.Clickable
	brCancelBtn     widget.Clickable
	brClearLogBtn   widget.Clickable
	brExportTxtBtn  widget.Clickable
	brExportJSONBtn widget.Clickable
	brCopyJSONBtn   widget.Clickable
	brTabPropsBtn   widget.Clickable
	brTabRawBtn     widget.Clickable
	brLinkList        widget.List
	brLinkBtns        []widget.Clickable
	brPropList        widget.List
	brEditList        widget.List
	brEditMode        bool
	brPatchTarget     string
	brPatchETag       string
	brAllowPatch      bool
	brEditFields      []redfish.EditableField
	brEditBools       []widget.Bool
	brEditEds         []widget.Editor
	brEditEnumOpen    int
	brEditEnumBtns    []widget.Clickable
	brEditEnumOptBtns []widget.Clickable
	brEditToggleBtn   widget.Clickable
	brSavePatchBtn    widget.Clickable
	ovDetailList      widget.List

	// BOM Collector page state
	bomCancel           context.CancelFunc
	bomBusy             bool
	bomStatus           string
	bomProgress         string
	bomErr              string
	bomHostChecks       map[string]*widget.Bool
	bomHostTplBtns      []widget.Clickable
	bomTemplateHost     string
	bomCatChecks        [18]widget.Bool
	bomCatRequireAll    [18]widget.Bool
	bomCatScope         [18]string // "", "host", "hgx"
	bomCatItemFilter    [18]string
	bomItemFilterForCat int
	bomItemFilterEd     widget.Editor
	bomScopeAllBtn      widget.Clickable
	bomScopeHostBtn     widget.Clickable
	bomScopeHgxBtn      widget.Clickable
	bomActiveCat        int
	bomFieldList        map[string][]bomFieldEntry
	bomFieldState       map[string]map[string]bomFieldChoice
	bomTemplateItems    map[string][]bomTemplateItem
	bomFieldSearchEd    widget.Editor
	bomTab              int // 0=Template Fields, 1=Collected Results
	bomResult           *export.BOMResult
	bomHeaderLoadTplBtn widget.Clickable
	bomHeaderSaveTplBtn widget.Clickable
	bomHeaderLoadCfgBtn widget.Clickable
	bomHeaderCancelBtn  widget.Clickable
	bomHeaderCollectBtn widget.Clickable
	bomHeaderExportBtn  widget.Clickable
	bomHostsAllBtn      widget.Clickable
	bomHostsNoneBtn     widget.Clickable
	bomCatsCommonBtn    widget.Clickable
	bomCatsAllBtn       widget.Clickable
	bomCatsNoneBtn      widget.Clickable
	bomFieldsCommonBtn  widget.Clickable
	bomFieldsAllBtn     widget.Clickable
	bomFieldsNoneBtn    widget.Clickable
	bomLoadTplBodyBtn   widget.Clickable
	bomExportBodyBtn    widget.Clickable
	bomTabFieldsBtn     widget.Clickable
	bomTabResultBtn     widget.Clickable
	bomCatPillBtns      [18]widget.Clickable
	bomHostList         widget.List
	bomCatList          widget.List
	bomFieldListWidget  widget.List
	bomResultList       widget.List
}

type bomFieldChoice struct {
	Checked  bool
	Required bool
}

type bomFieldEntry struct {
	Name       string
	Sample     string
	SearchBlob string
	Checked    widget.Bool
	Required   bool
	ReqBtn     widget.Clickable
}

type bomTemplateItem struct {
	URL        string
	ID         string
	Name       string
	Label      string
	IsHGX      bool
	Exact      map[string]string
	Norm       map[string]string
	CleanProps []redfish.PropertyRow
}

type browserLink struct {
	name string
	url  string
	desc string
}

var logSeverities = []string{"All", "Critical", "Fatal", "Warning", "Info", "OK", "Unknown"}
var logModes = []struct{ label, value, desc string }{
	{"IPMI SEL", "sel", "BMC System Event Log"},
	{"HGX Logs", "hgx", "NVIDIA HGX Baseboard EventLog"},
	{"All Services", "all", "All Redfish Log Services"},
}

// NewApp initializes state from saved settings.
func NewApp(theme *metro.Theme, invalidate func()) *App {
	s := config.Load()
	a := &App{
		session:           redfish.NewAppSession(),
		invalidate:        invalidate,
		theme:             theme,
		activePage:        PageConnect,
		connScheme:        s.Scheme,
		connAuthMode:      s.AuthMode,
		logSelectedIdx:    -1,
		logRawForIdx:      -1,
		logFilterExpanded: true,
		logSeverity:       "All",
		cmpSelectedIdx:    -1,
		cmpRawForIdx:      -1,
		kvmStatus:         "Connect to a BMC first to open Native KVM",
		logStatus:         "Select a log type and query; HGX reads only the specified EventLog",
		brTitle:           "Redfish Resource",
		brEditEnumOpen:    -1,
		bomHostChecks:       make(map[string]*widget.Bool),
		bomFieldList:        make(map[string][]bomFieldEntry),
		bomFieldState:       make(map[string]map[string]bomFieldChoice),
		bomTemplateItems:    make(map[string][]bomTemplateItem),
		bomItemFilterForCat: -1,
		bomStatus:           "Select hosts and component categories, then load template fields or collect BOM.",
	}
	a.hostList.Axis = 1
	a.connFormList.Axis = 1
	a.connResultList.Axis = 1
	a.ovScrollList.Axis = 1
	a.logList.Axis = 1
	a.logDetailList.Axis = 1
	a.cmpCatList.Axis = 1
	a.cmpItemList.Axis = 1
	a.cmpDetailList.Axis = 1
	a.brLinkList.Axis = 1
	a.brPropList.Axis = 1
	a.brEditList.Axis = 1
	a.ovDetailList.Axis = 1
	a.bomHostList.Axis = 1
	a.bomCatList.Axis = 1
	a.bomFieldListWidget.Axis = 1
	a.bomResultList.Axis = 1
	a.bomFieldSearchEd.SingleLine = true
	a.bomItemFilterEd.SingleLine = true
	a.setCommonBomCategories()
	a.setDefaultBomFields()

	a.connHostEd.Submit = true
	a.connUserEd.SingleLine = true
	a.connUserEd.SetText(s.UserName)
	a.connPassEd.SingleLine = true
	a.connPassEd.Submit = true
	a.connPassEd.Mask = '●'
	a.connPortEd.SingleLine = true
	a.connPortEd.SetText(strconv.Itoa(s.Port))
	a.connTimeoutEd.SingleLine = true
	a.connTimeoutEd.SetText(strconv.FormatFloat(s.TimeoutSeconds, 'f', -1, 64))
	a.connRetriesEd.SingleLine = true
	a.connRetriesEd.SetText(strconv.Itoa(s.Retries))
	a.connWorkersEd.SingleLine = true
	a.connWorkersEd.SetText(strconv.Itoa(s.Workers))
	a.connCAEd.SingleLine = true
	a.connCAEd.SetText(s.CAFilePath)
	a.connCredEd.SingleLine = true
	a.connInsecure.Value = s.Insecure
	a.connUseProxy.Value = s.UseProxy
	a.connSelectedHostIdx = -1

	a.logExactDateEd.SingleLine = true
	a.logExactTimeEd.SingleLine = true
	a.logStartDateEd.SingleLine = true
	a.logStartTimeEd.SingleLine = true
	a.logEndDateEd.SingleLine = true
	a.logEndTimeEd.SingleLine = true
	a.logDurationEd.SingleLine = true
	a.logLimitEd.SingleLine = true
	a.logLimitEd.SetText("200")
	a.logSearchEd.SingleLine = true
	a.logRawEd.ReadOnly = true

	a.cmpSearchEd.SingleLine = true
	a.cmpLimitEd.SingleLine = true
	a.cmpLimitEd.SetText("0")
	a.cmpRawEd.ReadOnly = true
	a.cmpMetricsEd.ReadOnly = true
	a.cmpCatBtns = make([]widget.Clickable, len(redfish.ComponentCategories))

	a.brPathEd.SingleLine = true
	a.brPathEd.Submit = true
	a.brPathEd.SetText("/redfish/v1/")
	a.brRawEd.ReadOnly = true

	a.ovPowerActions = []powerAction{
		{resetType: "On", label: "Power On", icon: metro.IconPowerOn, desc: "Power on the system"},
		{resetType: "GracefulShutdown", label: "Shutdown", icon: metro.IconShutdown, desc: "Shut down the system gracefully"},
		{resetType: "ForceOff", label: "Force Off", icon: metro.IconForceOff, desc: "Power off the system immediately"},
		{resetType: "ForceRestart", label: "Restart", icon: metro.IconRestart, desc: "Restart the system forcibly"},
		{resetType: "PowerCycle", label: "Power Cycle", icon: metro.IconPowerCycle, desc: "Power off and then power on the system"},
	}
	return a
}

// Shutdown cleanly stops KVM and closes all Redfish sessions (deleting session tokens).
func (a *App) Shutdown() {
	a.cancelAllOps()
	a.stopKvm()
	a.session.DisconnectAll()
}

func (a *App) wake() {
	if a.invalidate != nil {
		a.invalidate()
	}
}

func (a *App) postUI(fn func()) {
	a.uiMu.Lock()
	a.uiQueue = append(a.uiQueue, fn)
	a.uiMu.Unlock()
	a.wake()
}

func (a *App) drainUI() {
	a.uiMu.Lock()
	if len(a.uiQueue) == 0 {
		a.uiMu.Unlock()
		return
	}
	queue := a.uiQueue
	a.uiQueue = nil
	a.uiMu.Unlock()
	for _, fn := range queue {
		if fn != nil {
			fn()
		}
	}
}

func (a *App) cancelAllOps() {
	a.mu.Lock()
	cancels := []context.CancelFunc{a.connCancel, a.ovCancel, a.logCancel, a.cmpCancel, a.brCancel, a.bomCancel}
	a.connCancel, a.ovCancel, a.logCancel, a.cmpCancel, a.brCancel, a.bomCancel = nil, nil, nil, nil, nil, nil
	a.mu.Unlock()
	for _, fn := range cancels {
		if fn != nil {
			fn()
		}
	}
}

func (a *App) switchPage(p Page) {
	if a.activePage == PageKvm && p != PageKvm {
		a.stopKvm()
	}
	if a.activePage != p {
		a.pageAnim.Trigger(260 * time.Millisecond)
		a.appBarAnim.Trigger(220 * time.Millisecond)
		a.detailAnim.Trigger(220 * time.Millisecond)
	}
	a.activePage = p
	switch p {
	case PageOverview:
		if a.session.IsConnected() && (a.ovHost != a.currentHostName() || a.ovRootRes == nil) {
			a.loadOverview(false)
		}
	case PageKvm:
		a.startKvmIfNeeded()
	case PageLogs:
		if a.session.IsConnected() && a.logHost != a.currentHostName() {
			a.resetLogsForHost()
			// Never scan log services automatically when in HGX mode.
			if a.logMode != 1 {
				a.discoverLogServices(false)
			}
		} else if a.session.IsConnected() && a.logMode != 1 && len(a.logServices) == 0 && !a.logBusy {
			a.discoverLogServices(false)
		}
	case PageComponents:
		if a.session.IsConnected() && (a.cmpHost != a.currentHostName() || len(a.cmpAllItems) == 0) {
			a.loadComponents(false)
		}
	case PageBrowser:
		if a.session.IsConnected() && (a.brHost != a.currentHostName() || a.brResource == nil) {
			target := strings.TrimSpace(a.brPathEd.Text())
			if target == "" {
				target = "/redfish/v1/"
			}
			a.loadResource(target, false, false)
		}
	}
}

func (a *App) selectHost(idx int) {
	h := a.session.SelectHost(idx)
	if h == nil {
		return
	}
	a.detailAnim.Trigger(220 * time.Millisecond)
	// Reload only the current view cleanly without kicking user back to Overview.
	a.mu.Lock()
	a.ovHost = ""
	a.ovPowerTarget = ""
	a.ovBmcTarget = ""
	a.ovHgxBmcTarget = ""
	a.logHost = ""
	a.cmpHost = ""
	a.brHost = ""
	a.brHistory = nil
	a.mu.Unlock()
	if !h.IsOnline {
		a.stopKvm()
		a.wake()
		return
	}
	switch a.activePage {
	case PageOverview:
		a.loadOverview(false)
	case PageKvm:
		a.stopKvm()
		a.startKvmIfNeeded()
	case PageLogs:
		a.resetLogsForHost()
		if a.logMode != 1 {
			a.discoverLogServices(false)
		}
	case PageComponents:
		a.loadComponents(false)
	case PageBrowser:
		a.loadResource("/redfish/v1/", false, false)
	}
	a.wake()
}

func (a *App) openResourceURL(rawURL string) {
	if strings.TrimSpace(rawURL) == "" {
		return
	}
	if a.activePage == PageKvm {
		a.stopKvm()
	}
	a.activePage = PageBrowser
	a.pageAnim.Trigger(240 * time.Millisecond)
	a.detailAnim.Trigger(220 * time.Millisecond)
	a.appBarAnim.Trigger(220 * time.Millisecond)
	a.brPathEd.SetText(rawURL)
	// Atomic navigation: load target URL directly without any Loaded-event reset race.
	a.loadResource(rawURL, true, false)
	a.wake()
}

func (a *App) currentHostName() string {
	h := a.session.SelectedHost()
	if h == nil {
		return ""
	}
	return h.Host
}

func (a *App) showConfirm(title, message, target, primaryText string, danger bool, onConfirm func()) {
	a.modalAnim.Trigger(200 * time.Millisecond)
	a.confirm = confirmState{
		open:        true,
		title:       title,
		message:     message,
		target:      target,
		primaryText: primaryText,
		danger:      danger,
		onConfirm:   onConfirm,
	}
}

func (a *App) pickOpenFile(title string, exts []string, onPicked func(path string)) {
	go func() {
		p, err := platform.OpenFile(title, exts)
		if err == nil && p != "" {
			onPicked(p)
			a.wake()
			return
		}
		if errors.Is(err, platform.ErrDialogUnavailable) {
			a.postUI(func() {
				a.openFileBrowser(title, false, exts, "", onPicked)
			})
		}
	}()
}

func (a *App) exportTextFile(suggestedName, content string, isJSON bool, onDone func(msg string)) {
	ext := ".txt"
	title := "Export UTF-8 Text"
	if isJSON {
		ext = ".json"
		title = "Export Raw JSON"
	}
	a.exportBinaryFile(title, suggestedName, ext, []byte(content), onDone)
}

func (a *App) exportBinaryFile(title, suggestedName, ext string, data []byte, onDone func(msg string)) {
	writeFile := func(path string) {
		if path == "" {
			return
		}
		if ext != "" && !strings.HasSuffix(strings.ToLower(path), strings.ToLower(ext)) {
			path += ext
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			onDone("Export failed: " + err.Error())
		} else {
			onDone("Exported to " + filepath.Base(path))
		}
		a.wake()
	}
	go func() {
		p, err := platform.SaveFile(title, suggestedName, ext)
		if err == nil && p != "" {
			writeFile(p)
			return
		}
		if errors.Is(err, platform.ErrDialogUnavailable) {
			a.postUI(func() {
				a.openFileBrowser(title, true, []string{ext}, suggestedName+ext, writeFile)
			})
		}
	}()
}

func (a *App) handleGlobalKey(ev key.Event) bool {
	if ev.State != key.Press {
		return false
	}
	if ev.Name == key.NameEscape {
		if a.confirm.open {
			a.confirm.open = false
			return true
		}
		if a.fileBrowser.open {
			a.fileBrowser.open = false
			return true
		}
	}
	return false
}

func (a *App) startKvmIfNeeded() {
	h := a.session.SelectedHost()
	if h == nil || !h.IsOnline || h.Client == nil {
		a.mu.Lock()
		a.kvmStatus = "Connect to a BMC on the Hosts page first"
		a.mu.Unlock()
		return
	}
	a.mu.Lock()
	if a.kvmClient != nil && a.kvmHost == h.Host {
		a.mu.Unlock()
		return
	}
	a.mu.Unlock()
	a.stopKvm()
	a.mu.Lock()
	a.kvmHost = h.Host
	a.kvmStatus = "Initializing native KVM…"
	a.kvmLastSeq = 0
	a.kvmImageSeq = 0
	a.kvmImageOp = paint.ImageOp{}
	client := kvm.NewClient(h.Client, a.wake, func(msg string) {
		a.mu.Lock()
		a.kvmStatus = msg
		a.mu.Unlock()
		a.wake()
	})
	a.kvmClient = client
	a.mu.Unlock()
	client.Start()
}

func (a *App) stopKvm() {
	a.mu.Lock()
	client := a.kvmClient
	a.kvmClient = nil
	a.kvmHost = ""
	a.kvmLastSeq = 0
	a.kvmImageSeq = 0
	a.kvmImageOp = paint.ImageOp{}
	a.kvmFocused = false
	a.kvmMouseButtons = 0
	a.kvmHasMouse = false
	a.mu.Unlock()
	if client != nil {
		go client.Close()
	}
}

func parsePositiveInt(s string, fallback int) int {
	v, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return fallback
	}
	return v
}

func formatErrMsg(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.Canceled) {
		return "Operation canceled"
	}
	return err.Error()
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// Placeholder helper to avoid unused import errors if needed.
var _ = fmt.Sprintf
