package ui

import (
	"context"
	"fmt"
	"image/color"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/mrpoundsign/appinstaller/pkg/updater"

	"github.com/mrpoundsign/Hearsay/assets"
	"github.com/mrpoundsign/Hearsay/internal/config"
	"github.com/mrpoundsign/Hearsay/internal/listener"
	"github.com/mrpoundsign/TownCrier/pkg/audio"
	"github.com/mrpoundsign/TownCrier/pkg/tts"
)

// MainWindow hosts the Hearsay Radio Deck (Left Pane), Unified Live Log & Transport (Right Pane),
// and the compact Always-on-Top Mini Player view.
type MainWindow struct {
	App              fyne.App
	Window           fyne.Window
	Session          *listener.Session
	deviceEnumerator func() ([]audio.DeviceInfo, error)

	mu             sync.Mutex
	uiMu           sync.Mutex
	isMiniMode     bool
	logEntries     []listener.LogEntry
	deviceMap      map[string]string
	pendingRelease *updater.ReleaseInfo

	// Top Header & Accessibility Bar
	activeBadgeLbl     *widget.Label
	nowSpeakingLbl     *widget.Label
	miniNowSpeakingLbl *widget.Label
	lastStatusText     string
	uiScaleSel     *widget.Select
	fontScaleSel   *widget.Select
	highContrastCk *widget.Check
	speakEmotesCk  *widget.Check
	channelIconsCk *widget.Check
	miniToggleBtn  *TooltipButton
	updateBtn      *TooltipButton
	panicBtn       *TooltipButton
	miniPanicBtn   *TooltipButton
	tooltipLayer   *fyne.Container
	tooltipBubble  *fyne.Container
	tooltipText    *canvas.Text
	activeTipOwner fyne.CanvasObject

	// Quick Tune Bar
	PlatformSelect *widget.Select
	QuickTuneEntry *widget.Entry
	TuneInBtn      *TooltipButton
	tuneErrorLbl   *widget.Label

	// Left Pane: Active Streams Mixer & Saved Library
	leftSplit         *container.Split
	mixerCardsBox     *fyne.Container
	savedStreamersBox *fyne.Container
	lineupsBox        *fyne.Container
	libraryTabs       *container.AppTabs

	// Right Pane: Transport & Unified Live Log
	deviceSel        *widget.Select
	deviceRefreshBtn *TooltipButton
	masterVolSld     *widget.Slider
	masterVolLbl *widget.Label
	speedSld     *widget.Slider
	speedLbl     *widget.Label
	pauseBtn       *TooltipButton
	skipBtn        *TooltipButton
	replayBtn      *TooltipButton
	clearBtn       *TooltipButton
	logList        *widget.List
	logListWrap    *widthAwareBox
	logLayoutMu    sync.Mutex
	measureMsgLbl  *widget.Label
	logHeightCache map[logHeightKey]float32
	lastLogWidth   float32
	lastLogHeights map[widget.ListItemID]float32

	// Root containers for full mode vs mini-player mode
	fullRoot fyne.CanvasObject
	miniRoot fyne.CanvasObject

	// Global Hotkey Managers
	hkPause  *GlobalHotkeyManager
	hkSkip   *GlobalHotkeyManager
	hkReplay *GlobalHotkeyManager
	hkPanic  *GlobalHotkeyManager
}

// NewMainWindow constructs and wires the Hearsay MainWindow.
func NewMainWindow(app fyne.App, session *listener.Session, devEnum func() ([]audio.DeviceInfo, error)) *MainWindow {
	if devEnum == nil {
		devEnum = audio.EnumeratePlaybackDevices
	}
	cfg := session.ConfigSnapshot()
	ApplyUIScale(app, cfg.Accessibility.UIScale, cfg.Accessibility.FontScale, cfg.Accessibility.HighContrast)

	w := app.NewWindow("Hearsay " + AppVersion + " — Multi-Stream Live Chat Reader & Audio Mixer")
	w.Resize(fyne.NewSize(1180, 740))

	mw := &MainWindow{
		App:              app,
		Window:           w,
		Session:          session,
		deviceEnumerator: devEnum,
		deviceMap:        make(map[string]string),
	}

	mw.buildUI(cfg)
	mw.refreshMixerAndLibrary()
	mw.refreshLog()

	session.SetCallbacks(
		func() {
			fyne.Do(func() {
				mw.refreshLog()
			})
		},
		func() {
			fyne.Do(func() {
				mw.refreshMixerAndLibrary()
			})
		},
		func(entry *listener.LogEntry) {
			fyne.Do(func() {
				mw.updateNowSpeaking(entry)
			})
		},
	)

	mw.registerHotkeys(cfg.Accessibility.Hotkeys)

	w.Canvas().SetOnTypedKey(func(ev *fyne.KeyEvent) {
		if ev.Name == fyne.KeyEscape {
			mw.triggerTogglePanic()
		}
	})

	w.SetOnClosed(func() {
		mw.closeHotkeys()
	})

	w.SetContent(mw.fullRoot)
	mw.startStartupUpdateCheck()
	return mw
}

func (mw *MainWindow) startStartupUpdateCheck() {
	if testing.Testing() || mw.Session == nil {
		return
	}
	cfg := mw.Session.ConfigSnapshot()
	if cfg == nil || !cfg.Update.CheckOnStartup {
		return
	}

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()

		checker := NewHearsayUpdater()
		rel, isNewer, err := checker.CheckLatest(ctx, AppVersion)
		if err != nil || !isNewer || rel == nil {
			return
		}

		fyne.Do(func() {
			mw.mu.Lock()
			mw.pendingRelease = rel
			mw.mu.Unlock()

			if mw.updateBtn != nil {
				mw.updateBtn.SetText("Update v" + rel.Version)
				mw.updateBtn.Show()
			}
			if mw.nowSpeakingLbl != nil && (mw.lastStatusText == "" || strings.HasPrefix(mw.lastStatusText, "Idle")) {
				mw.nowSpeakingLbl.SetText("Update available: Hearsay v" + rel.Version + " — click 'Update' in the top bar.")
			}

			curCfg := mw.Session.ConfigSnapshot()
			if curCfg != nil && curCfg.Update.SkippedVersion == rel.Version {
				return
			}
			ShowHearsayUpdateDialog(mw.Window, mw.Session, rel)
		})
	}()
}

func (mw *MainWindow) buildUI(cfg *config.Config) {
	// 1. Top Header & Quick Controls Bar
	mw.activeBadgeLbl = widget.NewLabelWithStyle("Hearsay — 0 Active Streams", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	mw.activeBadgeLbl.Truncation = fyne.TextTruncateEllipsis
	mw.lastStatusText = "Idle — Listening for chat..."
	mw.nowSpeakingLbl = widget.NewLabelWithStyle(mw.lastStatusText, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	mw.nowSpeakingLbl.Truncation = fyne.TextTruncateEllipsis

	mw.uiScaleSel = widget.NewSelect(UIScaleOptions(), nil)
	mw.uiScaleSel.SetSelected(FormatUIScaleLabel(cfg.Accessibility.UIScale))

	scaleOptions := []string{"100%", "125%", "150%", "175%"}
	mw.fontScaleSel = widget.NewSelect(scaleOptions, nil)
	mw.fontScaleSel.SetSelected(formatScalePercent(cfg.Accessibility.FontScale))

	displayBtn := mw.newTipBtn("Display", theme.VisibilityIcon(), "Adjust UI scale and text size for readability", func() {
		if mw.Window == nil {
			return
		}
		displayForm := newTightVBox(8,
			container.NewBorder(nil, nil, newMinWidth(84, widget.NewLabel("UI Scale:")), nil, mw.uiScaleSel),
			container.NewBorder(nil, nil, newMinWidth(84, widget.NewLabel("Text Size:")), nil, mw.fontScaleSel),
		)
		d := dialog.NewCustom("Display & Readability", "Done", insetPad(4, 4, 4, 4, displayForm), mw.Window)
		d.Resize(fyne.NewSize(340, 175))
		d.Show()
	})
	displayBtn.Importance = widget.MediumImportance

	syncDisplayBtnLabel := func() {
		uiLbl := mw.uiScaleSel.Selected
		fontLbl := mw.fontScaleSel.Selected
		switch {
		case fontLbl != "" && fontLbl != "100%":
			displayBtn.SetText("Display · " + fontLbl)
		case uiLbl != "" && uiLbl != "100%":
			displayBtn.SetText("Display · " + uiLbl)
		default:
			displayBtn.SetText("Display")
		}
		displayBtn.Refresh()
	}
	syncDisplayBtnLabel()

	mw.uiScaleSel.OnChanged = func(selected string) {
		mode := ParseUIScaleLabel(selected)
		_ = mw.Session.UpdateConfig(func(c *config.Config) {
			c.Accessibility.UIScale = mode
		})
		sc := mw.Session.ConfigSnapshot()
		ApplyUIScale(mw.App, sc.Accessibility.UIScale, sc.Accessibility.FontScale, sc.Accessibility.HighContrast)
		syncDisplayBtnLabel()
		mw.refreshLog()
	}

	mw.fontScaleSel.OnChanged = func(selected string) {
		var scale float32 = 1.0
		switch selected {
		case "125%":
			scale = 1.25
		case "150%":
			scale = 1.50
		case "175%":
			scale = 1.75
		}
		_ = mw.Session.UpdateConfig(func(c *config.Config) {
			c.Accessibility.FontScale = scale
		})
		sc := mw.Session.ConfigSnapshot()
		mw.App.Settings().SetTheme(NewHearsayTheme(sc.Accessibility.FontScale, sc.Accessibility.HighContrast))
		if mw.leftSplit != nil {
			if scale >= 1.20 {
				mw.leftSplit.SetOffset(0.68)
			} else {
				mw.leftSplit.SetOffset(0.64)
			}
		}
		syncDisplayBtnLabel()
		mw.refreshMixerAndLibrary()
		mw.refreshLog()
	}

	mw.highContrastCk = widget.NewCheck("High Contrast", nil)
	mw.highContrastCk.SetChecked(cfg.Accessibility.HighContrast)
	mw.highContrastCk.OnChanged = func(checked bool) {
		_ = mw.Session.UpdateConfig(func(c *config.Config) {
			c.Accessibility.HighContrast = checked
		})
		sc := mw.Session.ConfigSnapshot()
		mw.App.Settings().SetTheme(NewHearsayTheme(sc.Accessibility.FontScale, sc.Accessibility.HighContrast))
		mw.refreshMixerAndLibrary()
		mw.refreshLog()
	}

	mw.miniToggleBtn = mw.newTipBtn(
		"Mini Player",
		theme.ViewRestoreIcon(),
		"Switch to compact Always-on-Top Mini Player window",
		func() {
			mw.ToggleMiniMode()
		},
	)

	mw.updateBtn = mw.newTipBtn(
		"Update",
		theme.DownloadIcon(),
		"A newer version of Hearsay is available — click to review and install",
		func() {
			mw.mu.Lock()
			rel := mw.pendingRelease
			mw.mu.Unlock()
			if rel != nil {
				ShowHearsayUpdateDialog(mw.Window, mw.Session, rel)
				return
			}
			TriggerManualUpdateCheck(mw.Window, mw.Session, func(msg string) {
				if mw.nowSpeakingLbl != nil {
					mw.nowSpeakingLbl.SetText(msg)
				}
			})
		},
	)
	mw.updateBtn.Importance = widget.HighImportance
	mw.updateBtn.Hide()

	settingsBtn := mw.newTipBtn(
		"Settings & Voices",
		theme.SettingsIcon(),
		"Configure Voice Packs, Coalescence, Usernames, Crowd Control & Hotkeys",
		func() {
			mw.showSettingsDialog()
		},
	)

	mw.panicBtn = mw.newTipBtn(
		"PANIC MUTE",
		theme.VolumeMuteIcon(),
		"Emergency Mute: Immediately stop audio and flush speech queue (Ctrl+Shift+M / Esc)",
		func() {
			mw.triggerTogglePanic()
		},
	)
	mw.panicBtn.Importance = widget.DangerImportance

	headerActionsRow := container.NewBorder(
		nil, nil,
		nil,
		container.NewHBox(
			displayBtn,
			mw.highContrastCk,
			newHSpacer(4),
			mw.miniToggleBtn,
			mw.updateBtn,
			settingsBtn,
			newHSpacer(4),
			mw.panicBtn,
		),
		mw.activeBadgeLbl,
	)
	nowSpeakingBanner := newCompactSurfaceCard(
		container.NewBorder(nil, nil, newStatusDot(colorEmeraldFocus, 9), nil, mw.nowSpeakingLbl),
		cfg.Accessibility.HighContrast,
	)
	headerTop := container.NewVBox(headerActionsRow, nowSpeakingBanner)

	// 2. Left Pane — Radio Deck (Platform Selector + Channel Name)
	mw.PlatformSelect = widget.NewSelect([]string{"Twitch", "YouTube", "Kick", "TikTok"}, nil)
	mw.PlatformSelect.SetSelected("Twitch")

	mw.QuickTuneEntry = widget.NewEntry()
	mw.QuickTuneEntry.SetPlaceHolder("Channel name or stream URL...")
	mw.QuickTuneEntry.OnSubmitted = func(_ string) {
		mw.handleTuneIn()
	}

	mw.TuneInBtn = mw.newTipBtn(
		"Tune In",
		theme.MediaPlayIcon(),
		"Connect to the selected platform and channel (or pasted stream URL)",
		func() {
			mw.handleTuneIn()
		},
	)
	mw.TuneInBtn.Importance = widget.HighImportance

	mw.tuneErrorLbl = widget.NewLabel("")
	mw.tuneErrorLbl.Hide()

	quickTuneHeader := widget.NewLabelWithStyle("Quick Tune — Platform & Channel", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	quickTuneHeader.Truncation = fyne.TextTruncateEllipsis

	quickTuneBox := newSurfaceCard(container.NewVBox(
		quickTuneHeader,
		container.NewBorder(nil, nil, mw.PlatformSelect, mw.TuneInBtn, mw.QuickTuneEntry),
		mw.tuneErrorLbl,
	), cfg.Accessibility.HighContrast)

	mw.mixerCardsBox = newTightVBox(6)
	mixerScroll := container.NewVScroll(insetPad(2, 14, 6, 2, mw.mixerCardsBox))
	mixerScroll.SetMinSize(fyne.NewSize(260, 200))

	mw.savedStreamersBox = container.NewVBox()
	mw.lineupsBox = container.NewVBox()

	addSavedStreamerBtn := mw.newTipBtn(
		"Add Saved Streamer",
		theme.ContentAddIcon(),
		"Bookmark a creator with one or more platform channels",
		func() {
			mw.showSavedStreamerDialog(nil)
		},
	)
	saveLineupBtn := mw.newTipBtn(
		"Save Active Streams as Lineup",
		theme.DocumentSaveIcon(),
		"Save all currently active streams and their Left/Right stereo panning as a 1-click preset",
		func() {
			mw.showSaveLineupDialog()
		},
	)

	savedStreamersTab := container.NewBorder(
		insetPad(6, 14, 4, 4, addSavedStreamerBtn),
		nil, nil, nil,
		container.NewVScroll(insetPad(2, 14, 6, 4, mw.savedStreamersBox)),
	)
	lineupsTab := container.NewBorder(
		insetPad(6, 14, 4, 4, saveLineupBtn),
		nil, nil, nil,
		container.NewVScroll(insetPad(2, 14, 6, 4, mw.lineupsBox)),
	)

	mw.libraryTabs = container.NewAppTabs(
		container.NewTabItemWithIcon("Saved Streamers", theme.AccountIcon(), savedStreamersTab),
		container.NewTabItemWithIcon("Lineups / Co-Streams", theme.ListIcon(), lineupsTab),
	)

	mixerHeader := widget.NewLabelWithStyle("Active Streams Mixer", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	mixerHeader.Truncation = fyne.TextTruncateEllipsis

	mw.leftSplit = container.NewVSplit(
		container.NewBorder(
			container.NewVBox(quickTuneBox, insetPad(4, 2, 2, 2, mixerHeader)),
			nil, nil, nil,
			mixerScroll,
		),
		mw.libraryTabs,
	)
	if cfg.Accessibility.FontScale >= 1.20 {
		mw.leftSplit.Offset = 0.68
	} else {
		mw.leftSplit.Offset = 0.64
	}

	// 3. Right Pane — Transport & Unified Live Log (compact min-width so HSplit is freely resizable)
	mw.buildTransportWidgets(cfg)
	mw.buildLiveLogWidget()
	mw.logListWrap = newWidthAwareBox(mw.logList, func(w float32) {
		mw.syncLogHeights(w)
	})

	logHeader := widget.NewLabelWithStyle("Unified Live Log", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	logHeader.Truncation = fyne.TextTruncateEllipsis

	mw.speakEmotesCk = widget.NewCheck("Speak Emotes", nil)
	mw.speakEmotesCk.SetChecked(cfg.Audio.SpeakEmotes)
	mw.speakEmotesCk.OnChanged = func(checked bool) {
		_ = mw.Session.UpdateConfig(func(c *config.Config) {
			c.Audio.SpeakEmotes = checked
		})
	}

	mw.channelIconsCk = widget.NewCheck("Channel Icons", nil)
	mw.channelIconsCk.SetChecked(cfg.Accessibility.ShowChannelIcons)
	mw.channelIconsCk.OnChanged = func(checked bool) {
		_ = mw.Session.UpdateConfig(func(c *config.Config) {
			c.Accessibility.ShowChannelIcons = checked
		})
		mw.refreshLog()
	}

	logHeaderRow := insetPad(2, 6, 2, 4, container.NewBorder(
		nil, nil, nil,
		container.NewHBox(mw.speakEmotesCk, mw.channelIconsCk),
		logHeader,
	))

	transportCard := newSurfaceCard(mw.buildTransportBar(), cfg.Accessibility.HighContrast)

	rightPane := insetPad(0, 4, 4, 8, container.NewBorder(
		container.NewVBox(
			transportCard,
			logHeaderRow,
			widget.NewSeparator(),
		),
		nil, nil, nil,
		mw.logListWrap,
	))

	mainSplit := container.NewHSplit(insetPad(0, 6, 0, 0, mw.leftSplit), rightPane)
	mainSplit.Offset = 0.48

	mw.tooltipBubble, mw.tooltipText = buildTooltipBubble()
	mw.tooltipLayer = container.NewWithoutLayout(mw.tooltipBubble)

	baseFullRoot := insetPad(8, 12, 10, 12, container.NewBorder(
		container.NewVBox(headerTop, widget.NewSeparator()),
		nil, nil, nil,
		mainSplit,
	))
	mw.fullRoot = container.NewStack(baseFullRoot, mw.tooltipLayer)

	mw.miniRoot = mw.buildMiniPlayerRoot()
}

func (mw *MainWindow) enumerateDeviceOptions(targetDeviceID string) ([]string, map[string]string, string) {
	devOptions := []string{"System Default"}
	devMap := map[string]string{"System Default": ""}
	selectedDevLabel := "System Default"

	if mw.deviceEnumerator != nil {
		if devs, err := mw.deviceEnumerator(); err == nil {
			for _, d := range devs {
				label := d.Name
				if d.IsDefault {
					label += " (Default)"
				}
				devOptions = append(devOptions, label)
				devMap[label] = d.ID
				if targetDeviceID != "" && audio.MatchHexDeviceIDStrings(d.ID, targetDeviceID) {
					selectedDevLabel = label
				}
			}
		}
	}
	return devOptions, devMap, selectedDevLabel
}

func (mw *MainWindow) refreshOutputDeviceSelect() {
	if mw.deviceSel == nil {
		return
	}
	cfg := mw.Session.ConfigSnapshot()
	devOptions, devMap, selectedLabel := mw.enumerateDeviceOptions(cfg.Audio.OutputDeviceID)
	mw.mu.Lock()
	mw.deviceMap = devMap
	mw.mu.Unlock()

	prevCb := mw.deviceSel.OnChanged
	mw.deviceSel.OnChanged = nil
	mw.deviceSel.Options = devOptions
	mw.deviceSel.SetSelected(selectedLabel)
	mw.deviceSel.Refresh()
	mw.deviceSel.OnChanged = prevCb
}

func (mw *MainWindow) buildTransportWidgets(cfg *config.Config) {
	devOptions, devMap, selectedDevLabel := mw.enumerateDeviceOptions(cfg.Audio.OutputDeviceID)
	mw.mu.Lock()
	mw.deviceMap = devMap
	mw.mu.Unlock()

	mw.deviceSel = widget.NewSelect(devOptions, nil)
	mw.deviceSel.SetSelected(selectedDevLabel)
	mw.deviceSel.OnChanged = func(selected string) {
		mw.mu.Lock()
		devID := mw.deviceMap[selected]
		mw.mu.Unlock()
		_ = mw.Session.UpdateConfig(func(c *config.Config) {
			c.Audio.OutputDeviceID = devID
		})
	}

	mw.deviceRefreshBtn = mw.newTipBtn(
		"",
		theme.ViewRefreshIcon(),
		"Refresh audio output device list",
		func() {
			mw.refreshOutputDeviceSelect()
		},
	)

	mw.masterVolLbl = widget.NewLabel(fmt.Sprintf("Master Vol: %.0f%%", cfg.Audio.MasterVolume*100))
	mw.masterVolSld = widget.NewSlider(0, 200)
	mw.masterVolSld.Step = 5
	mw.masterVolSld.Value = cfg.Audio.MasterVolume * 100
	mw.masterVolSld.OnChanged = func(v float64) {
		mw.masterVolLbl.SetText(fmt.Sprintf("Master Vol: %.0f%%", v))
		_ = mw.Session.UpdateConfig(func(c *config.Config) {
			c.Audio.MasterVolume = v / 100.0
		})
	}

	mw.speedLbl = widget.NewLabel(fmt.Sprintf("Speed: %.1fx", cfg.Audio.DefaultSpeed))
	mw.speedSld = widget.NewSlider(0.7, 2.0)
	mw.speedSld.Step = 0.1
	mw.speedSld.Value = cfg.Audio.DefaultSpeed
	mw.speedSld.OnChanged = func(v float64) {
		mw.speedLbl.SetText(fmt.Sprintf("Speed: %.1fx", v))
		_ = mw.Session.UpdateConfig(func(c *config.Config) {
			c.Audio.DefaultSpeed = v
		})
	}

	mw.pauseBtn = mw.newTipBtn(
		"Pause",
		theme.MediaPauseIcon(),
		"Pause or resume TTS speech queue (Ctrl+Shift+P)",
		func() {
			paused := mw.Session.TogglePause()
			if paused {
				mw.pauseBtn.SetText("Resume")
				mw.pauseBtn.SetIcon(theme.MediaPlayIcon())
				mw.pauseBtn.Importance = widget.HighImportance
			} else {
				mw.pauseBtn.SetText("Pause")
				mw.pauseBtn.SetIcon(theme.MediaPauseIcon())
				mw.pauseBtn.Importance = widget.MediumImportance
			}
			mw.pauseBtn.Refresh()
		},
	)
	mw.pauseBtn.Importance = widget.MediumImportance

	mw.skipBtn = mw.newTipBtn(
		"Skip",
		theme.MediaSkipNextIcon(),
		"Skip the currently speaking message (Ctrl+Shift+S)",
		func() {
			mw.Session.SkipCurrent()
		},
	)
	mw.skipBtn.Importance = widget.MediumImportance

	mw.replayBtn = mw.newTipBtn(
		"Replay",
		theme.MediaReplayIcon(),
		"Replay the last spoken chat message aloud (Ctrl+Shift+R)",
		func() {
			mw.Session.ReplayLast()
		},
	)
	mw.replayBtn.Importance = widget.MediumImportance

	mw.clearBtn = mw.newTipBtn(
		"Clear",
		theme.DeleteIcon(),
		"Clear all pending messages waiting in the speech queue",
		func() {
			mw.Session.ClearQueue()
		},
	)
	mw.clearBtn.Importance = widget.LowImportance
}

func (mw *MainWindow) buildTransportBar() fyne.CanvasObject {
	outputRow := container.NewBorder(nil, nil, widget.NewLabel("Output:"), mw.deviceRefreshBtn, mw.deviceSel)
	slidersRow := newWeightedTwoCol(0.50, 14,
		container.NewBorder(nil, nil, mw.masterVolLbl, nil, mw.masterVolSld),
		container.NewBorder(nil, nil, mw.speedLbl, nil, mw.speedSld),
	)
	buttonsRow := container.NewHBox(
		mw.pauseBtn,
		mw.skipBtn,
		mw.replayBtn,
		mw.clearBtn,
	)
	return container.NewVBox(outputRow, slidersRow, buttonsRow)
}

type logRowWidget struct {
	widget.BaseWidget
	accentBar *canvas.Rectangle
	badge     *pillBadgeWidget
	platImg   *canvas.Image
	chanImg   *canvas.Image
	panPill   *pillBadgeWidget
	chanLbl   *widget.Label
	userLbl   *clickableChatterLabel
	msgLbl    *widget.Label
	replayBtn *TooltipButton
	moreBtn   *TooltipButton
	prefixBox *fyne.Container
	topRow    *fyne.Container
	body      *fyne.Container
	root      fyne.CanvasObject
}

func newLogRowWidget(mw *MainWindow) *logRowWidget {
	accentBar := canvas.NewRectangle(color.Transparent)
	accentBar.SetMinSize(fyne.NewSize(3, 10))

	badge := newPillBadgeWidget()

	platImg := canvas.NewImageFromResource(assets.TwitchIcon)
	platImg.FillMode = canvas.ImageFillContain
	platImg.SetMinSize(fyne.NewSize(16, 16))

	chanImg := canvas.NewImageFromResource(assets.GenericStreamIcon)
	chanImg.FillMode = canvas.ImageFillContain
	chanImg.SetMinSize(fyne.NewSize(18, 18))
	chanImg.Hide()

	panPill := newPillBadgeWidget()
	panPill.Hide()

	chanLbl := widget.NewLabel("Channel · C")
	userLbl := newClickableChatterLabel(mw.showTooltipForObject, mw.hideTooltipForObject)

	prefixBox := container.NewHBox(
		badge,
		container.NewCenter(platImg),
		container.NewCenter(chanImg),
		panPill,
		chanLbl,
		newHSpacer(4),
	)

	replayBtn := mw.newTipBtn("", theme.MediaReplayIcon(), "Replay this message aloud", nil)
	replayBtn.Importance = widget.LowImportance
	moreBtn := mw.newTipBtn("", theme.MoreHorizontalIcon(), "More actions (VIP, Assign Voice, Mute)", nil)
	moreBtn.Importance = widget.LowImportance
	actions := container.NewHBox(replayBtn, newHSpacer(2), moreBtn)

	topRow := container.NewBorder(nil, nil, prefixBox, actions, userLbl)

	msgLbl := widget.NewLabel("Message template")
	msgLbl.Wrapping = fyne.TextWrapWord

	body := newTopAndFill(2, topRow, msgLbl)
	root := container.NewBorder(nil, nil, accentBar, nil, insetPad(2, 16, 2, 8, body))

	rw := &logRowWidget{
		accentBar: accentBar,
		badge:     badge,
		platImg:   platImg,
		chanImg:   chanImg,
		panPill:   panPill,
		chanLbl:   chanLbl,
		userLbl:   userLbl,
		msgLbl:    msgLbl,
		replayBtn: replayBtn,
		moreBtn:   moreBtn,
		prefixBox: prefixBox,
		topRow:    topRow,
		body:      body,
		root:      root,
	}
	rw.ExtendBaseWidget(rw)
	return rw
}

func (rw *logRowWidget) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(rw.root)
}

func (mw *MainWindow) buildLiveLogWidget() {
	mw.logList = widget.NewList(
		func() int {
			mw.mu.Lock()
			defer mw.mu.Unlock()
			return len(mw.logEntries)
		},
		func() fyne.CanvasObject {
			return newLogRowWidget(mw)
		},
		func(id widget.ListItemID, item fyne.CanvasObject) {
			mw.mu.Lock()
			idx := len(mw.logEntries) - 1 - id
			if idx < 0 || idx >= len(mw.logEntries) {
				mw.mu.Unlock()
				return
			}
			entry := mw.logEntries[idx]
			mw.mu.Unlock()

			cfg := mw.Session.ConfigSnapshot()
			showChanIcons := cfg.Accessibility.ShowChannelIcons
			highContrast := cfg.Accessibility.HighContrast

			rw := item.(*logRowWidget)
			applyLogStatusBadge(rw.badge, rw.accentBar, entry)

			rw.platImg.Resource = assets.PlatformIcon(entry.Platform)
			rw.platImg.Refresh()

			panTag := formatPanBadge(entry.Pan)
			if showChanIcons {
				rw.chanLbl.Hide()
				rw.chanImg.Resource = ChannelAvatarResource(entry.Platform, entry.Channel, func() {
					mw.refreshLog()
				})
				rw.chanImg.Show()
				rw.chanImg.Refresh()
				rw.panPill.SetPill(panTag, color.NRGBA{R: 0x2B, G: 0x3B, B: 0x52, A: 0xFF}, color.NRGBA{R: 0xF8, G: 0xFA, B: 0xFC, A: 0xFF})
				rw.panPill.Show()
				rw.panPill.Refresh()
			} else {
				rw.chanImg.Hide()
				rw.panPill.Hide()
				rw.chanLbl.SetText(fmt.Sprintf("%s · %s", entry.Channel, panTag))
				rw.chanLbl.Show()
				rw.chanLbl.Refresh()
			}

			displayName := entry.EffectiveDisplayName()
			handle := entry.ProfileHandle()

			colHex := entry.UserColor
			if colHex == "" {
				colHex = listener.ResolveChatterColorHex(entry.Platform, displayName, "")
			}
			rawCol := ParseHexColor(colHex, color.NRGBA{R: 0x38, G: 0xBD, B: 0xF8, A: 0xFF})
			userCol := ensureReadableOnDark(rawCol, highContrast)
			profURL := listener.ProfileURL(entry.Platform, handle, entry.UserID)
			var onUserTap func()
			tip := fmt.Sprintf("Chatter: %s (%s)", displayName, entry.Platform)
			if profURL != "" {
				cleanHandle := strings.TrimPrefix(handle, "@")
				if displayName != "" && !strings.EqualFold(displayName, cleanHandle) {
					tip = fmt.Sprintf("Open %s (@%s) profile in browser: %s", displayName, cleanHandle, profURL)
				} else {
					tip = fmt.Sprintf("Open @%s profile in browser: %s", cleanHandle, profURL)
				}
				onUserTap = func() {
					if u, err := url.Parse(profURL); err == nil {
						_ = mw.App.OpenURL(u)
					}
				}
			}
			if streamTip := formatHearsayStreamTooltip(entry); streamTip != "" {
				tip += "\n" + streamTip
			}
			rw.userLbl.SetChatter(displayName+":", userCol, tip, onUserTap)

			rw.msgLbl.SetText(entry.Text)

			rw.badge.Refresh()
			rw.prefixBox.Refresh()
			rw.topRow.Refresh()
			rw.body.Refresh()
			rw.root.Refresh()

			entryID := entry.ID
			entryCopy := entry
			rw.replayBtn.SetTooltip(fmt.Sprintf("Replay message from %s aloud", displayName))
			rw.replayBtn.OnTapped = func() {
				mw.hideTooltip(nil)
				mw.Session.ReplayEntry(entryID)
			}
			rw.moreBtn.SetTooltip(fmt.Sprintf("More actions for %s (VIP, Voice, Mute)", displayName))
			rw.moreBtn.OnTapped = func() {
				mw.hideTooltip(nil)
				mw.showChatterActionsMenu(rw.moreBtn, entryCopy)
			}
		},
	)
}

func (mw *MainWindow) showChatterActionsMenu(anchor fyne.CanvasObject, entry listener.LogEntry) {
	if mw.Window == nil || mw.Window.Canvas() == nil {
		return
	}
	displayName := entry.EffectiveDisplayName()
	handle := entry.ProfileHandle()
	var menuItems []*fyne.MenuItem
	profURL := listener.ProfileURL(entry.Platform, handle, entry.UserID)
	if profURL != "" {
		platName := entry.Platform
		if platName == "" {
			platName = "Profile"
		}
		menuItems = append(menuItems, fyne.NewMenuItem("Open "+platName+" Profile ("+profURL+")", func() {
			if u, err := url.Parse(profURL); err == nil {
				_ = mw.App.OpenURL(u)
			}
		}))
		menuItems = append(menuItems, fyne.NewMenuItemSeparator())
	}
	vipItem := fyne.NewMenuItem("Toggle Priority VIP / Friend ("+displayName+")", func() {
		mw.Session.TogglePriorityFriend(handle)
		mw.refreshLog()
	})
	voiceItem := fyne.NewMenuItem("Assign Neural Voice to "+displayName+"…", func() {
		mw.showAssignVoiceDialog(handle)
	})
	muteItem := fyne.NewMenuItem("Mute / Ignore "+displayName, func() {
		mw.Session.MuteChatter(handle)
		mw.refreshLog()
	})
	menuItems = append(menuItems, vipItem, voiceItem, fyne.NewMenuItemSeparator(), muteItem)
	menu := fyne.NewMenu("", menuItems...)

	pos := fyne.CurrentApp().Driver().AbsolutePositionForObject(anchor)
	pos = pos.Add(fyne.NewPos(0, anchor.Size().Height))
	widget.ShowPopUpMenuAtPosition(menu, mw.Window.Canvas(), pos)
}

func (mw *MainWindow) buildMiniPlayerRoot() fyne.CanvasObject {
	expandBtn := mw.newTipBtn("Full Deck", theme.ViewFullScreenIcon(), "Expand back to Full Radio Deck view", func() {
		mw.ToggleMiniMode()
	})
	var miniPauseBtn *TooltipButton
	miniPauseBtn = mw.newTipBtn("", theme.MediaPauseIcon(), "Pause or resume TTS speech queue", func() {
		paused := mw.Session.TogglePause()
		if paused {
			mw.pauseBtn.SetText("Resume")
			mw.pauseBtn.SetIcon(theme.MediaPlayIcon())
			mw.pauseBtn.Importance = widget.HighImportance
			miniPauseBtn.SetIcon(theme.MediaPlayIcon())
			miniPauseBtn.Importance = widget.HighImportance
		} else {
			mw.pauseBtn.SetText("Pause")
			mw.pauseBtn.SetIcon(theme.MediaPauseIcon())
			mw.pauseBtn.Importance = widget.MediumImportance
			miniPauseBtn.SetIcon(theme.MediaPauseIcon())
			miniPauseBtn.Importance = widget.MediumImportance
		}
		mw.pauseBtn.Refresh()
		miniPauseBtn.Refresh()
	})
	miniPauseBtn.Importance = widget.MediumImportance
	miniSkipBtn := mw.newTipBtn("", theme.MediaSkipNextIcon(), "Skip currently speaking message", func() {
		mw.Session.SkipCurrent()
	})
	miniSkipBtn.Importance = widget.MediumImportance
	miniReplayBtn := mw.newTipBtn("", theme.MediaReplayIcon(), "Replay last spoken message", func() {
		mw.Session.ReplayLast()
	})
	miniReplayBtn.Importance = widget.MediumImportance
	miniPanicBtn := mw.newTipBtn("MUTE", theme.VolumeMuteIcon(), "Emergency Mute & clear speech queue", func() {
		mw.triggerTogglePanic()
	})
	miniPanicBtn.Importance = widget.DangerImportance
	mw.miniPanicBtn = miniPanicBtn

	mw.miniNowSpeakingLbl = widget.NewLabelWithStyle(mw.lastStatusText, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	mw.miniNowSpeakingLbl.Wrapping = fyne.TextWrapWord
	miniBanner := newCompactSurfaceCard(
		container.NewBorder(nil, nil, newStatusDot(colorEmeraldFocus, 8), nil, mw.miniNowSpeakingLbl),
		false,
	)

	topBar := container.NewBorder(
		nil, nil,
		widget.NewLabelWithStyle("Hearsay Mini", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		container.NewHBox(miniPauseBtn, miniSkipBtn, miniReplayBtn, newHSpacer(6), miniPanicBtn, newHSpacer(4), expandBtn),
		nil,
	)

	return insetPad(8, 10, 8, 10, container.NewBorder(
		container.NewVBox(topBar, miniBanner, widget.NewSeparator()),
		nil, nil, nil,
		mw.logListWrap,
	))
}

// ToggleMiniMode switches the window between the Full Radio Deck and the compact Always-on-Top Mini Player.
func (mw *MainWindow) ToggleMiniMode() {
	mw.uiMu.Lock()
	mw.mu.Lock()
	mw.isMiniMode = !mw.isMiniMode
	mini := mw.isMiniMode
	mw.mu.Unlock()

	if mini {
		mw.Window.SetContent(mw.miniRoot)
		mw.Window.Resize(fyne.NewSize(500, 415))
		mw.syncLogHeights(480)
	} else {
		mw.Window.SetContent(mw.fullRoot)
		mw.Window.Resize(fyne.NewSize(1180, 740))
		mw.syncLogHeights(580)
	}
	mw.uiMu.Unlock()

	mw.refreshLog()
}

// IsMiniMode reports whether the window is currently in compact Mini Player mode.
func (mw *MainWindow) IsMiniMode() bool {
	mw.mu.Lock()
	defer mw.mu.Unlock()
	return mw.isMiniMode
}

func (mw *MainWindow) handleTuneIn() {
	raw := strings.TrimSpace(mw.QuickTuneEntry.Text)
	if raw == "" {
		mw.tuneErrorLbl.SetText("Please enter a channel name or paste a live stream URL.")
		mw.tuneErrorLbl.Show()
		return
	}
	fallback := strings.ToLower(strings.TrimSpace(mw.PlatformSelect.Selected))
	if fallback == "" || fallback == "auto / url" {
		fallback = "twitch"
	}

	slotCfg, err := mw.Session.TuneIn(raw, fallback)
	if err != nil {
		mw.tuneErrorLbl.SetText("Warning: " + err.Error())
		mw.tuneErrorLbl.Show()
		return
	}
	mw.PlatformSelect.SetSelected(assets.PlatformDisplayName(slotCfg.Platform))
	mw.tuneErrorLbl.Hide()
	mw.QuickTuneEntry.SetText("")
	mw.refreshMixerAndLibrary()
}

func (mw *MainWindow) refreshMixerAndLibrary() {
	mw.uiMu.Lock()
	defer mw.uiMu.Unlock()

	slots := mw.Session.SlotsSnapshot()
	streamWord := "Streams"
	if len(slots) == 1 {
		streamWord = "Stream"
	}
	mw.activeBadgeLbl.SetText(fmt.Sprintf("Hearsay — %d Active %s", len(slots), streamWord))

	mw.mixerCardsBox.RemoveAll()
	if len(slots) == 0 {
		emptyLbl := newSubtleLabel("No active streams. Select a platform and enter a channel above, or launch a Saved Streamer or Lineup below.")
		emptyLbl.Alignment = fyne.TextAlignCenter
		mw.mixerCardsBox.Add(container.NewPadded(emptyLbl))
	} else {
		for _, st := range slots {
			mw.mixerCardsBox.Add(mw.buildSlotCard(st))
		}
	}
	mw.mixerCardsBox.Refresh()

	cfg := mw.Session.ConfigSnapshot()
	mw.savedStreamersBox.RemoveAll()
	if len(cfg.SavedStreamers) == 0 {
		emptySaved := newSubtleLabel("No saved streamers yet. Click Save on any active stream or Add Saved Streamer.")
		mw.savedStreamersBox.Add(emptySaved)
	} else {
		for _, st := range cfg.SavedStreamers {
			streamer := st
			iconsBox := container.NewHBox()
			platNames := make([]string, 0, len(streamer.Channels))
			for _, c := range streamer.Channels {
				img := canvas.NewImageFromResource(assets.PlatformIcon(c.Platform))
				img.FillMode = canvas.ImageFillContain
				img.SetMinSize(fyne.NewSize(16, 16))
				iconsBox.Add(container.NewCenter(img))
				pName := assets.PlatformDisplayName(c.Platform)
				cleanCh := strings.TrimLeft(strings.TrimSpace(c.Channel), "@")
				if !strings.EqualFold(cleanCh, streamer.DisplayName) {
					platNames = append(platNames, fmt.Sprintf("%s: %s", pName, cleanCh))
				} else {
					platNames = append(platNames, pName)
				}
			}
			lbl := widget.NewLabel(fmt.Sprintf("%s  ·  %s", streamer.DisplayName, strings.Join(platNames, " · ")))
			lbl.Truncation = fyne.TextTruncateEllipsis

			tuneBtn := mw.newTipBtn("Tune In", theme.MediaPlayIcon(), "Connect to "+streamer.DisplayName, func() {
				_ = mw.Session.ActivateStreamer(streamer)
			})
			editBtn := mw.newTipBtn("", theme.DocumentCreateIcon(), "Edit "+streamer.DisplayName, func() {
				cp := streamer
				mw.showSavedStreamerDialog(&cp)
			})
			delBtn := mw.newTipBtn("", theme.DeleteIcon(), "Remove "+streamer.DisplayName+" from Saved Streamers", func() {
				_ = mw.Session.UpdateConfig(func(c *config.Config) {
					c.RemoveSavedStreamer(streamer.ID)
				})
				mw.refreshMixerAndLibrary()
			})
			delBtn.Importance = widget.LowImportance
			row := insetPad(2, 2, 2, 2, container.NewBorder(nil, nil, iconsBox, container.NewHBox(tuneBtn, editBtn, delBtn), lbl))
			mw.savedStreamersBox.Add(row)
		}
	}
	mw.savedStreamersBox.Refresh()

	mw.lineupsBox.RemoveAll()
	if len(cfg.Lineups) == 0 {
		emptyLineups := newSubtleLabel("No saved lineups yet. Tune in to multiple streams, set their Left/Right stereo pan, and click Save Active Streams as Lineup.")
		mw.lineupsBox.Add(emptyLineups)
	} else {
		for _, l := range cfg.Lineups {
			lineup := l
			lbl := widget.NewLabel(fmt.Sprintf("%s (%d streams)", lineup.Name, len(lineup.Slots)))
			lbl.Truncation = fyne.TextTruncateEllipsis
			launchBtn := mw.newTipBtn("Launch", theme.MediaPlayIcon(), "Launch lineup "+lineup.Name, func() {
				_ = mw.Session.ActivateLineup(lineup, true)
			})
			delBtn := mw.newTipBtn("", theme.DeleteIcon(), "Delete lineup "+lineup.Name, func() {
				_ = mw.Session.UpdateConfig(func(c *config.Config) {
					c.RemoveLineup(lineup.ID)
				})
				mw.refreshMixerAndLibrary()
			})
			delBtn.Importance = widget.LowImportance
			row := insetPad(2, 2, 2, 2, container.NewBorder(nil, nil, nil, container.NewHBox(launchBtn, delBtn), lbl))
			mw.lineupsBox.Add(row)
		}
	}
	mw.lineupsBox.Refresh()
}

func (mw *MainWindow) buildSlotCard(st listener.SlotState) fyne.CanvasObject {
	slotID := st.Config.SlotID()
	statusLabel := "OFFLINE"
	badgeBg := color.NRGBA{R: 0x33, G: 0x41, B: 0x55, A: 0xFF}
	badgeFg := color.NRGBA{R: 0xCB, G: 0xD5, B: 0xE1, A: 0xFF}
	switch st.Status {
	case "connected":
		statusLabel = "LIVE"
		badgeBg = color.NRGBA{R: 0x06, G: 0x4E, B: 0x3B, A: 0xFF}
		badgeFg = color.NRGBA{R: 0x6E, G: 0xE7, B: 0xB7, A: 0xFF}
	case "waiting", "connecting":
		statusLabel = "WAIT"
		badgeBg = color.NRGBA{R: 0x78, G: 0x35, B: 0x0F, A: 0xFF}
		badgeFg = color.NRGBA{R: 0xFD, G: 0xE6, B: 0x8A, A: 0xFF}
	}
	statusPill := newPillBadge(statusLabel, badgeBg, badgeFg)

	platIcon := canvas.NewImageFromResource(assets.PlatformIcon(st.Config.Platform))
	platIcon.FillMode = canvas.ImageFillContain
	platIcon.SetMinSize(fyne.NewSize(18, 18))

	var leadingIcon fyne.CanvasObject = container.NewCenter(platIcon)
	if st.Status == "connected" && st.StreamCount > 1 {
		countCircle := canvas.NewCircle(color.NRGBA{R: 0x22, G: 0xC5, B: 0x5E, A: 0xFF})
		countTxt := canvas.NewText(strconv.Itoa(st.StreamCount), color.NRGBA{R: 0x0F, G: 0x17, B: 0x2A, A: 0xFF})
		countTxt.TextStyle = fyne.TextStyle{Bold: true}
		countTxt.TextSize = 10
		countTxt.Alignment = fyne.TextAlignCenter
		countBadge := container.NewGridWrap(
			fyne.NewSize(15, 15),
			container.NewStack(countCircle, container.NewCenter(countTxt)),
		)
		leadingIcon = container.NewHBox(container.NewCenter(platIcon), container.NewCenter(countBadge))
	}
	leftIdentity := container.NewHBox(leadingIcon, container.NewCenter(statusPill))

	titleLbl := widget.NewLabelWithStyle(
		st.Config.EffectiveLabel(),
		fyne.TextAlignLeading,
		fyne.TextStyle{Bold: true},
	)
	titleLbl.Truncation = fyne.TextTruncateEllipsis

	muteText := "On"
	muteIcon := theme.VolumeUpIcon()
	if st.Config.Muted {
		muteText = "Muted"
		muteIcon = theme.VolumeMuteIcon()
	}
	var muteBtn *TooltipButton
	muteBtn = mw.newTipBtn(muteText, muteIcon, "Toggle TTS audio for "+st.Config.EffectiveLabel(), func() {
		var nowMuted bool
		mw.Session.UpdateSlot(slotID, func(sc *config.StreamSlotConfig) {
			sc.Muted = !sc.Muted
			nowMuted = sc.Muted
		})
		if nowMuted {
			muteBtn.SetText("Muted")
			muteBtn.SetIcon(theme.VolumeMuteIcon())
		} else {
			muteBtn.SetText("On")
			muteBtn.SetIcon(theme.VolumeUpIcon())
		}
	})

	var moreStreamBtn *TooltipButton
	moreStreamBtn = mw.newTipBtn("", theme.MoreHorizontalIcon(), "Stream options (Bookmark to Saved Streamers, Disconnect)", func() {
		if mw.Window == nil || mw.Window.Canvas() == nil {
			return
		}
		bookmarkItem := fyne.NewMenuItem("Bookmark "+st.Config.EffectiveLabel()+" to Saved Streamers", func() {
			_ = mw.Session.UpdateConfig(func(c *config.Config) {
				c.AddOrUpdateSavedStreamer(config.SavedStreamer{
					ID:          strings.ToLower(st.Config.EffectiveLabel()),
					DisplayName: st.Config.EffectiveLabel(),
					Channels:    []config.StreamSlotConfig{st.Config},
				})
			})
			mw.refreshMixerAndLibrary()
		})
		removeItem := fyne.NewMenuItem("Disconnect & Remove "+st.Config.EffectiveLabel(), func() {
			_ = mw.Session.RemoveSlot(slotID)
		})
		menu := fyne.NewMenu("", bookmarkItem, fyne.NewMenuItemSeparator(), removeItem)
		pos := fyne.CurrentApp().Driver().AbsolutePositionForObject(moreStreamBtn)
		pos = pos.Add(fyne.NewPos(0, moreStreamBtn.Size().Height))
		widget.ShowPopUpMenuAtPosition(menu, mw.Window.Canvas(), pos)
	})
	moreStreamBtn.Importance = widget.MediumImportance

	filterOptions := []string{
		"Global",
		"All Chat",
		"Subs / VIPs",
		"Mods / @You",
	}
	filterSel := widget.NewSelect(filterOptions, nil)
	switch st.Config.CrowdFilter {
	case config.FilterAll:
		filterSel.SetSelected("All Chat")
	case config.FilterSubsVIPsMods:
		filterSel.SetSelected("Subs / VIPs")
	case config.FilterModsStreamerMentions:
		filterSel.SetSelected("Mods / @You")
	default:
		filterSel.SetSelected("Global")
	}
	filterSel.OnChanged = func(choice string) {
		mode := ""
		switch choice {
		case "All Chat":
			mode = config.FilterAll
		case "Subs / VIPs":
			mode = config.FilterSubsVIPsMods
		case "Mods / @You":
			mode = config.FilterModsStreamerMentions
		}
		mw.Session.UpdateSlot(slotID, func(sc *config.StreamSlotConfig) {
			sc.CrowdFilter = mode
		})
	}
	filterWrap := newMinWidth(max(float32(118), theme.TextSize()*8.5), filterSel)

	headerRow := container.NewBorder(nil, nil, leftIdentity, container.NewHBox(filterWrap, muteBtn, moreStreamBtn), titleLbl)

	// Volume & Stereo Pan controls
	volLbl := widget.NewLabel(fmt.Sprintf("Vol: %.0f%%", st.Config.Volume*100))
	volSld := widget.NewSlider(0, 200)
	volSld.Step = 5
	volSld.Value = st.Config.Volume * 100
	volSld.OnChanged = func(v float64) {
		volLbl.SetText(fmt.Sprintf("Vol: %.0f%%", v))
		mw.Session.UpdateSlot(slotID, func(sc *config.StreamSlotConfig) {
			sc.Volume = v / 100.0
		})
	}

	panLbl := widget.NewLabel("Pan: " + formatPanBadge(st.Config.Pan))
	panSld := widget.NewSlider(-100, 100)
	panSld.Step = 5
	panSld.Value = st.Config.Pan * 100

	var panLBtn, panCBtn, panRBtn *TooltipButton
	syncPanButtons := func(pan float64) {
		if panLBtn == nil || panCBtn == nil || panRBtn == nil {
			return
		}
		panLBtn.Importance = widget.MediumImportance
		panCBtn.Importance = widget.MediumImportance
		panRBtn.Importance = widget.MediumImportance
		switch {
		case pan <= -0.25:
			panLBtn.Importance = widget.HighImportance
		case pan >= 0.25:
			panRBtn.Importance = widget.HighImportance
		default:
			panCBtn.Importance = widget.HighImportance
		}
		panLBtn.Refresh()
		panCBtn.Refresh()
		panRBtn.Refresh()
	}

	panSld.OnChanged = func(v float64) {
		panVal := v / 100.0
		panLbl.SetText("Pan: " + formatPanBadge(panVal))
		syncPanButtons(panVal)
		mw.Session.UpdateSlot(slotID, func(sc *config.StreamSlotConfig) {
			sc.Pan = panVal
		})
	}

	panLBtn = mw.newTipBtn("L", nil, "Pan stream audio 75% Left", func() { panSld.SetValue(-75) })
	panCBtn = mw.newTipBtn("C", nil, "Center stream audio (Both ears)", func() { panSld.SetValue(0) })
	panRBtn = mw.newTipBtn("R", nil, "Pan stream audio 75% Right", func() { panSld.SetValue(75) })
	syncPanButtons(st.Config.Pan)

	volBox := container.NewBorder(nil, nil, newMinWidth(max(float32(74), theme.TextSize()*5.4), volLbl), nil, volSld)
	panBox := container.NewBorder(nil, nil, newMinWidth(max(float32(66), theme.TextSize()*4.8), panLbl), container.NewHBox(panLBtn, panCBtn, panRBtn), panSld)
	mixerRow := newWeightedTwoCol(0.42, 12, volBox, panBox)

	accent := canvas.NewRectangle(platformAccentColor(st.Config.Platform))
	accent.CornerRadius = 2
	accent.SetMinSize(fyne.NewSize(3, 10))

	return newCompactSurfaceCard(container.NewBorder(
		nil, nil, accent, nil,
		insetPad(0, 0, 0, 8, newTightVBox(3,
			headerRow,
			mixerRow,
		)),
	), false)
}

type logHeightKey struct {
	text           string
	widthBucket    int
	textSizeTenths int
}

func logMessageContentWidth(listWidth float32) float32 {
	overhead := float32(3+8+16+10) + 3*theme.Padding() + theme.ScrollBarSize()
	return max(float32(120), listWidth-overhead)
}

func (mw *MainWindow) measureLogRowHeight(text string, listWidth float32) float32 {
	msgW := logMessageContentWidth(listWidth)
	curTextSize := theme.TextSize()
	key := logHeightKey{
		text:           text,
		widthBucket:    int(msgW / 4),
		textSizeTenths: int(math.Round(float64(curTextSize * 10))),
	}

	mw.logLayoutMu.Lock()
	defer mw.logLayoutMu.Unlock()

	if mw.logHeightCache == nil {
		mw.logHeightCache = make(map[logHeightKey]float32, 64)
	}
	if h, ok := mw.logHeightCache[key]; ok {
		return h
	}

	if mw.measureMsgLbl == nil {
		mw.measureMsgLbl = widget.NewLabel("")
		mw.measureMsgLbl.Wrapping = fyne.TextWrapWord
		_ = mw.measureMsgLbl.CreateRenderer()
	}
	mw.measureMsgLbl.SetText(text)
	mw.measureMsgLbl.Refresh()
	mw.measureMsgLbl.Resize(fyne.NewSize(msgW, 1))
	msgH := mw.measureMsgLbl.MinSize().Height

	topH := max(theme.IconInlineSize()+2*theme.InnerPadding(), curTextSize+2*theme.InnerPadding()) + 4
	rowH := max(float32(48), topH+2+msgH+8)

	if len(mw.logHeightCache) > 1000 {
		clear(mw.logHeightCache)
	}
	mw.logHeightCache[key] = rowH
	return rowH
}

func (mw *MainWindow) syncLogHeights(listWidth float32) {
	if mw.logList == nil {
		return
	}
	if listWidth <= 0 {
		mw.logLayoutMu.Lock()
		listWidth = mw.lastLogWidth
		mw.logLayoutMu.Unlock()
	}
	if listWidth <= 0 {
		listWidth = mw.logList.Size().Width
	}
	if listWidth <= 0 {
		listWidth = 480
	}

	mw.mu.Lock()
	entries := slices.Clone(mw.logEntries)
	mw.mu.Unlock()

	heights := make(map[widget.ListItemID]float32, len(entries))
	for id := range len(entries) {
		entry := entries[len(entries)-1-id]
		h := mw.measureLogRowHeight(entry.Text, listWidth)
		heights[id] = h
		mw.logList.SetItemHeight(id, h)
	}

	mw.logLayoutMu.Lock()
	mw.lastLogWidth = listWidth
	mw.lastLogHeights = heights
	mw.logLayoutMu.Unlock()
}

func (mw *MainWindow) refreshLog() {
	mw.uiMu.Lock()
	defer mw.uiMu.Unlock()

	entries := mw.Session.LogSnapshot()
	mw.mu.Lock()
	mw.logEntries = slices.Clone(entries)
	mw.mu.Unlock()
	if mw.logList != nil {
		mw.syncLogHeights(mw.logList.Size().Width)
		mw.logList.Refresh()
	}
}

func (mw *MainWindow) triggerTogglePanic() {
	panicked := mw.Session.TogglePanic()
	mw.syncPanicUI(panicked)
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return strings.TrimRight(string(runes[:maxRunes-1]), " ") + "…"
}

func (mw *MainWindow) setStatusBannerText(text string) {
	if mw.nowSpeakingLbl != nil {
		mw.nowSpeakingLbl.SetText(text)
	}
	if mw.miniNowSpeakingLbl != nil {
		mw.miniNowSpeakingLbl.SetText(truncateRunes(text, 115))
	}
}

func (mw *MainWindow) syncPanicUI(panicked bool) {
	mw.uiMu.Lock()
	defer mw.uiMu.Unlock()

	hk := mw.Session.ConfigSnapshot().Accessibility.Hotkeys.PanicMute
	if hk == "" {
		hk = "Ctrl+Shift+M"
	}
	if mw.panicBtn != nil {
		if panicked {
			mw.panicBtn.SetText("🚨 PANIC MUTED (Unmute)")
			mw.panicBtn.SetIcon(theme.VolumeUpIcon())
			mw.panicBtn.Importance = widget.WarningImportance
			mw.panicBtn.SetTooltip(fmt.Sprintf("Panic Mute Active — Click or press %s / Esc to unmute and resume", hk))
		} else {
			mw.panicBtn.SetText("PANIC MUTE")
			mw.panicBtn.SetIcon(theme.VolumeMuteIcon())
			mw.panicBtn.Importance = widget.DangerImportance
			mw.panicBtn.SetTooltip(fmt.Sprintf("Emergency Mute: Immediately stop audio and flush speech queue (%s / Esc)", hk))
		}
		mw.panicBtn.Refresh()
	}
	if mw.miniPanicBtn != nil {
		if panicked {
			mw.miniPanicBtn.SetText("UNMUTE")
			mw.miniPanicBtn.SetIcon(theme.VolumeUpIcon())
			mw.miniPanicBtn.Importance = widget.WarningImportance
		} else {
			mw.miniPanicBtn.SetText("MUTE")
			mw.miniPanicBtn.SetIcon(theme.VolumeMuteIcon())
			mw.miniPanicBtn.Importance = widget.DangerImportance
		}
		mw.miniPanicBtn.Refresh()
	}
	if panicked {
		mw.lastStatusText = fmt.Sprintf("🚨 PANIC MUTE ACTIVE — Speech halted & queue cleared. Click Unmute or press %s / Esc to resume.", hk)
		mw.setStatusBannerText(mw.lastStatusText)
	} else {
		mw.lastStatusText = "Idle — Listening for chat..."
		mw.setStatusBannerText(mw.lastStatusText)
	}
}

func (mw *MainWindow) updateNowSpeaking(entry *listener.LogEntry) {
	mw.uiMu.Lock()
	defer mw.uiMu.Unlock()

	if entry == nil {
		if mw.Session.IsPanicked() {
			hk := mw.Session.ConfigSnapshot().Accessibility.Hotkeys.PanicMute
			if hk == "" {
				hk = "Ctrl+Shift+M"
			}
			mw.lastStatusText = fmt.Sprintf("🚨 PANIC MUTE ACTIVE — Speech halted & queue cleared. Click Unmute or press %s / Esc to resume.", hk)
		} else {
			mw.lastStatusText = "Idle — Listening for chat..."
		}
		mw.setStatusBannerText(mw.lastStatusText)
		return
	}
	mw.lastStatusText = fmt.Sprintf("%s (%s) · %s: %s", entry.Channel, formatPanBadge(entry.Pan), entry.EffectiveDisplayName(), entry.Text)
	mw.setStatusBannerText(mw.lastStatusText)
}

func (mw *MainWindow) registerHotkeys(hk config.HotkeyConfig) {
	mw.closeHotkeys()

	mw.hkPause = NewGlobalHotkeyManagerWithID(HotkeyIDPauseResume, func() {
		fyne.Do(func() {
			paused := mw.Session.TogglePause()
			if paused {
				mw.pauseBtn.SetText("Resume")
				mw.pauseBtn.SetIcon(theme.MediaPlayIcon())
				mw.pauseBtn.Importance = widget.HighImportance
			} else {
				mw.pauseBtn.SetText("Pause")
				mw.pauseBtn.SetIcon(theme.MediaPauseIcon())
				mw.pauseBtn.Importance = widget.MediumImportance
			}
			mw.pauseBtn.Refresh()
		})
	})
	_ = mw.hkPause.Register(hk.PauseResume)

	mw.hkSkip = NewGlobalHotkeyManagerWithID(HotkeyIDSkipCurrent, func() {
		mw.Session.SkipCurrent()
	})
	_ = mw.hkSkip.Register(hk.SkipCurrent)

	mw.hkReplay = NewGlobalHotkeyManagerWithID(HotkeyIDReplayLast, func() {
		mw.Session.ReplayLast()
	})
	_ = mw.hkReplay.Register(hk.ReplayLast)

	mw.hkPanic = NewGlobalHotkeyManagerWithID(HotkeyIDPanicMute, func() {
		fyne.Do(func() {
			mw.triggerTogglePanic()
		})
	})
	_ = mw.hkPanic.Register(hk.PanicMute)
}

func (mw *MainWindow) closeHotkeys() {
	if mw.hkPause != nil {
		mw.hkPause.Close()
	}
	if mw.hkSkip != nil {
		mw.hkSkip.Close()
	}
	if mw.hkReplay != nil {
		mw.hkReplay.Close()
	}
	if mw.hkPanic != nil {
		mw.hkPanic.Close()
	}
}

func (mw *MainWindow) showSaveLineupDialog() {
	nameEntry := widget.NewEntry()
	nameEntry.SetPlaceHolder("e.g. Friday Co-Stream (Left & Right)")
	content := container.NewVBox(
		widget.NewLabel("Save all currently active streams and their stereo panning as a 1-click preset:"),
		nameEntry,
	)
	d := dialog.NewCustomConfirm("Save Active Streams as Lineup", "Save Lineup", "Cancel", content, func(ok bool) {
		if !ok || strings.TrimSpace(nameEntry.Text) == "" {
			return
		}
		_, _ = mw.Session.SaveCurrentAsLineup(nameEntry.Text)
		mw.refreshMixerAndLibrary()
	}, mw.Window)
	d.Resize(fyne.NewSize(440, 190))
	d.Show()
}

type streamerChannelRow struct {
	platSel   *widget.Select
	chanEntry *widget.Entry
	rowObj    fyne.CanvasObject
}

func (mw *MainWindow) showSavedStreamerDialog(existing *config.SavedStreamer) {
	nameEntry := widget.NewEntry()
	nameEntry.SetPlaceHolder("Optional — defaults to first channel name (e.g. MoCoMade)")
	if existing != nil {
		nameEntry.SetText(existing.DisplayName)
	}

	rowsBox := container.NewVBox()
	var rows []*streamerChannelRow

	var rebuildRows func()
	rebuildRows = func() {
		rowsBox.RemoveAll()
		for i, r := range rows {
			idx := i
			row := r
			delBtn := mw.newTipBtn("", theme.DeleteIcon(), "Remove this platform channel row", func() {
				if len(rows) <= 1 {
					row.chanEntry.SetText("")
					return
				}
				rows = slices.Delete(rows, idx, idx+1)
				rebuildRows()
			})
			delBtn.Importance = widget.MediumImportance
			row.rowObj = insetPad(2, 4, 2, 0, container.NewBorder(nil, nil, row.platSel, delBtn, row.chanEntry))
			rowsBox.Add(row.rowObj)
		}
		rowsBox.Refresh()
	}

	addRow := func(plat string, ch string) {
		sel := widget.NewSelect([]string{"Twitch", "YouTube", "Kick", "TikTok"}, nil)
		sel.SetSelected(assets.PlatformDisplayName(plat))
		ent := widget.NewEntry()
		ent.SetPlaceHolder("Channel name or URL (e.g. MoCoMade)")
		ent.SetText(ch)
		rows = append(rows, &streamerChannelRow{
			platSel:   sel,
			chanEntry: ent,
		})
		rebuildRows()
	}

	if existing != nil && len(existing.Channels) > 0 {
		for _, ch := range existing.Channels {
			addRow(ch.Platform, strings.TrimLeft(strings.TrimSpace(ch.Channel), "@"))
		}
	} else {
		addRow("twitch", "")
	}

	addPlatformBtn := mw.newTipBtn("Add Another Platform", theme.ContentAddIcon(), "Add another streaming service for this creator (e.g. YouTube + Twitch)", func() {
		addRow("youtube", "")
	})
	addPlatformBtn.Importance = widget.MediumImportance

	rowsScroll := container.NewVScroll(rowsBox)
	rowsScroll.SetMinSize(fyne.NewSize(460, 96))

	content := container.NewVBox(
		widget.NewLabelWithStyle("Display Name / Nickname (Optional):", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		nameEntry,
		widget.NewSeparator(),
		widget.NewLabelWithStyle("Platform & Channel Name(s):", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		newSubtleLabel("Enter a channel name or paste a stream URL (no @ needed)."),
		rowsScroll,
		container.NewHBox(addPlatformBtn),
		widget.NewSeparator(),
	)

	title := "Add Saved Streamer"
	if existing != nil {
		title = "Edit Saved Streamer — " + existing.DisplayName
	}

	d := dialog.NewCustomConfirm(title, "Save Streamer", "Cancel", content, func(ok bool) {
		if !ok {
			return
		}
		var channels []config.StreamSlotConfig
		for _, r := range rows {
			rawCh := strings.TrimSpace(r.chanEntry.Text)
			if rawCh == "" {
				continue
			}
			fallbackPlat := strings.ToLower(strings.TrimSpace(r.platSel.Selected))
			plat, ch, err := listener.ParseTargetInput(rawCh, fallbackPlat)
			if err == nil && plat != "" && ch != "" {
				channels = append(channels, config.StreamSlotConfig{
					Platform: plat,
					Channel:  ch,
					Volume:   1.0,
				})
			}
		}
		if len(channels) == 0 {
			return
		}
		dispName := strings.TrimSpace(nameEntry.Text)
		if dispName == "" {
			dispName = channels[0].Channel
		}
		for i := range channels {
			channels[i].DisplayName = dispName
		}
		id := strings.ToLower(dispName)
		if existing != nil && strings.TrimSpace(existing.ID) != "" {
			id = existing.ID
		}
		_ = mw.Session.UpdateConfig(func(c *config.Config) {
			c.AddOrUpdateSavedStreamer(config.SavedStreamer{
				ID:          id,
				DisplayName: dispName,
				Channels:    channels,
			})
		})
		mw.refreshMixerAndLibrary()
	}, mw.Window)
	d.Resize(fyne.NewSize(520, 325))
	d.Show()
}

func (mw *MainWindow) showAssignVoiceDialog(username string) {
	cfg := mw.Session.ConfigSnapshot()
	voiceLabels, labelToID := availableVoiceOptions(cfg, mw.Session.Engine())
	options := append([]string{"(Auto Hash Voice)"}, voiceLabels...)
	voiceSel := widget.NewSelect(options, nil)

	cleanUser := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(username), "@"))
	currentVoice := cfg.Identity.ChatterVoices[cleanUser]
	if currentVoice != "" {
		voiceSel.SetSelected(tts.VoiceDisplayName(currentVoice))
	} else {
		voiceSel.SetSelected("(Auto Hash Voice)")
	}

	initMult := 1.0
	if m, ok := cfg.Identity.ChatterSpeeds[cleanUser]; ok && m > 0 {
		initMult = m
	}
	baseSpeed := cfg.Audio.DefaultSpeed
	if baseSpeed <= 0 {
		baseSpeed = 1.0
	}
	formatMultText := func(mult float64) string {
		eff := min(max(baseSpeed*mult, 0.25), 3.0)
		return fmt.Sprintf("Speed Multiplier: %.2fx (Effective: %.2fx)", mult, eff)
	}
	speedLbl := widget.NewLabel(formatMultText(initMult))
	speedSld := widget.NewSlider(0.5, 2.0)
	speedSld.Step = 0.05
	speedSld.SetValue(initMult)
	speedSld.OnChanged = func(val float64) {
		speedLbl.SetText(formatMultText(val))
	}

	previewBtn := mw.newTipBtn("Preview Voice", theme.MediaPlayIcon(), "Hear a sample of this voice at the selected speed multiplier", func() {
		choice := voiceSel.Selected
		vid := labelToID[choice]
		if vid == "" && choice != "(Auto Hash Voice)" {
			vid = tts.VoiceIDFromLabel(choice)
		}
		mw.Session.PreviewVoiceWithSpeed(vid, speedSld.Value, fmt.Sprintf("Hello, this is %s speaking in chat!", username))
	})

	content := container.NewVBox(
		widget.NewLabel(fmt.Sprintf("Select a neural TTS voice and speed multiplier for %s:", username)),
		voiceSel,
		speedLbl,
		speedSld,
		previewBtn,
	)

	d := dialog.NewCustomConfirm("Assign Voice & Speed to "+username, "Save Voice", "Cancel", content, func(ok bool) {
		if !ok {
			return
		}
		choice := voiceSel.Selected
		vid := ""
		if choice != "(Auto Hash Voice)" {
			vid = labelToID[choice]
			if vid == "" {
				vid = tts.VoiceIDFromLabel(choice)
			}
		}
		mw.Session.AssignChatterVoiceAndSpeed(username, vid, speedSld.Value)
	}, mw.Window)
	d.Resize(fyne.NewSize(460, 290))
	d.Show()
}

func formatScalePercent(scale float32) string {
	switch {
	case scale >= 1.70:
		return "175%"
	case scale >= 1.45:
		return "150%"
	case scale >= 1.20:
		return "125%"
	default:
		return "100%"
	}
}

func formatPanBadge(pan float64) string {
	switch {
	case pan <= -0.15:
		return fmt.Sprintf("L%.0f", -pan*100)
	case pan >= 0.15:
		return fmt.Sprintf("R%.0f", pan*100)
	default:
		return "C"
	}
}

func applyLogStatusBadge(badge *pillBadgeWidget, accent *canvas.Rectangle, entry listener.LogEntry) {
	accentCol := color.Color(color.Transparent)
	switch entry.Status {
	case listener.StatusSpeaking:
		badge.SetPill("SPEAKING", color.NRGBA{R: 0x04, G: 0x78, B: 0x57, A: 0xFF}, color.NRGBA{R: 0xEC, G: 0xFD, B: 0xF5, A: 0xFF})
		accentCol = colorEmeraldFocus
	case listener.StatusQueued:
		badge.SetPill("QUEUED", color.NRGBA{R: 0x1E, G: 0x3A, B: 0x5F, A: 0xFF}, color.NRGBA{R: 0x93, G: 0xC5, B: 0xFD, A: 0xFF})
	case listener.StatusSpoken:
		if entry.IsMention {
			badge.SetPill("MENTION", color.NRGBA{R: 0x06, G: 0x5F, B: 0x46, A: 0xFF}, color.NRGBA{R: 0xA7, G: 0xF3, B: 0xD0, A: 0xFF})
			accentCol = colorEmeraldFocus
		} else {
			badge.SetDot(colorEmeraldFocus)
		}
	case listener.StatusSkipped:
		if entry.SkipReason == "own_message" {
			badge.SetPill("YOU", color.NRGBA{R: 0x31, G: 0x2E, B: 0x81, A: 0xFF}, color.NRGBA{R: 0xC7, G: 0xD2, B: 0xFE, A: 0xFF})
			accentCol = color.NRGBA{R: 0x81, G: 0x8C, B: 0xF8, A: 0xFF}
		} else {
			badge.SetPill(formatSkipBadgeLabel(entry.SkipReason), color.NRGBA{R: 0x33, G: 0x41, B: 0x55, A: 0xFF}, color.NRGBA{R: 0xCB, G: 0xD5, B: 0xE1, A: 0xFF})
		}
	default:
		badge.SetPill("CHAT", color.NRGBA{R: 0x33, G: 0x41, B: 0x55, A: 0xFF}, color.NRGBA{R: 0xCB, G: 0xD5, B: 0xE1, A: 0xFF})
	}
	if accent != nil {
		accent.FillColor = accentCol
		accent.Refresh()
	}
}

func formatSkipBadgeLabel(reason string) string {
	switch reason {
	case "own_message":
		return "YOU"
	case "empty_message":
		return "EMOTE"
	case "short_hype_spam":
		return "SPAM"
	case "slot_muted":
		return "MUTED"
	case "panic_muted":
		return "PANIC"
	case "muted_chatter":
		return "IGNORED"
	case "chatter_cooldown":
		return "COOLDOWN"
	case "global_pacing":
		return "PACING"
	case "queue_cleared":
		return "CLEARED"
	case "stale_ttl":
		return "STALE"
	default:
		return "SKIP"
	}
}

func formatHearsayStreamTooltip(entry listener.LogEntry) string {
	orient := strings.ToLower(strings.TrimSpace(entry.StreamOrientation))
	var orientLabel string
	switch orient {
	case "vertical":
		orientLabel = "Vertical"
	case "horizontal":
		orientLabel = "Horizontal"
	}
	title := strings.TrimSpace(entry.StreamTitle)
	sid := strings.TrimSpace(entry.StreamID)
	if orientLabel == "" && title == "" && sid == "" {
		return ""
	}
	header := "Stream"
	if orientLabel != "" {
		header += " (" + orientLabel + ")"
	}
	switch {
	case title != "" && sid != "":
		return header + ": " + title + " (" + sid + ")"
	case title != "":
		return header + ": " + title
	case sid != "":
		return header + ": " + sid
	default:
		return header
	}
}
