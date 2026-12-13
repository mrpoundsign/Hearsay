package ui

import (
	"context"
	"fmt"
	"image/color"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/mrpoundsign/Hearsay/assets"
	"github.com/mrpoundsign/Hearsay/internal/config"
	"github.com/mrpoundsign/TownCrier/pkg/chat"
	tcConfig "github.com/mrpoundsign/TownCrier/pkg/config"
	"github.com/mrpoundsign/TownCrier/pkg/translate"
	"github.com/mrpoundsign/TownCrier/pkg/tts"
)

var resolveModelDir = tts.DefaultModelDir
var formatModelDirDisplay = func(dir string) string { return dir }

var coalesceOptions = []string{
	"Off (Always speak username)",
	"10 seconds",
	"15 seconds",
	"30 seconds (Default)",
	"60 seconds",
	"120 seconds",
}

func coalesceSecToLabel(sec int) string {
	switch sec {
	case 0:
		return "Off (Always speak username)"
	case 10:
		return "10 seconds"
	case 15:
		return "15 seconds"
	case 60:
		return "60 seconds"
	case 120:
		return "120 seconds"
	default:
		return "30 seconds (Default)"
	}
}

func labelToCoalesceSec(lbl string) int {
	switch lbl {
	case "Off (Always speak username)":
		return 0
	case "10 seconds":
		return 10
	case "15 seconds":
		return 15
	case "60 seconds":
		return 60
	case "120 seconds":
		return 120
	default:
		return 30
	}
}

var duplicateWordsOptions = []string{
	"Unlimited",
	"1 word",
	"2 words (Default)",
	"3 words",
}

func dupWordsToLabel(maxWords int) string {
	switch maxWords {
	case 0:
		return "Unlimited"
	case 1:
		return "1 word"
	case 3:
		return "3 words"
	default:
		return "2 words (Default)"
	}
}

func labelToDupWords(lbl string) int {
	switch lbl {
	case "Unlimited":
		return 0
	case "1 word":
		return 1
	case "3 words":
		return 3
	default:
		return 2
	}
}

var unknownGenderOptions = []string{
	"Balanced (50/50)",
	"Prefer Feminine Voices",
	"Prefer Masculine Voices",
	"Prefer Neutral / Blended Voices",
	"Use Default Voice",
}

func unknownGenderPolicyToLabel(policy string) string {
	switch strings.ToLower(strings.TrimSpace(policy)) {
	case "prefer_feminine":
		return "Prefer Feminine Voices"
	case "prefer_masculine":
		return "Prefer Masculine Voices"
	case "prefer_neutral":
		return "Prefer Neutral / Blended Voices"
	case "default_voice":
		return "Use Default Voice"
	default:
		return "Balanced (50/50)"
	}
}

func labelToUnknownGenderPolicy(lbl string) string {
	switch lbl {
	case "Prefer Feminine Voices":
		return "prefer_feminine"
	case "Prefer Masculine Voices":
		return "prefer_masculine"
	case "Prefer Neutral / Blended Voices":
		return "prefer_neutral"
	case "Use Default Voice":
		return "default_voice"
	default:
		return "balanced"
	}
}

func availableVoiceOptions(cfg *config.Config, eng tts.Engine) ([]string, map[string]string) {
	families := cfg.Audio.EffectiveEnabledModels()
	rawLabels := tts.VoiceDisplayLabelsForModels(families)
	labels := make([]string, 0, len(rawLabels))
	labelToID := make(map[string]string, len(rawLabels))
	for _, lbl := range rawLabels {
		labels = append(labels, lbl)
		labelToID[lbl] = tts.VoiceIDFromLabel(lbl)
	}
	if len(labels) == 0 && eng != nil {
		for _, id := range eng.Voices() {
			lbl := tts.VoiceDisplayName(id)
			labels = append(labels, lbl)
			labelToID[lbl] = id
		}
	}
	return labels, labelToID
}

func (mw *MainWindow) showSettingsDialog() {
	_ = mw.showSettingsDialogOnTab(0)
}

func (mw *MainWindow) showSettingsDialogOnTab(tabIndex int) *container.AppTabs {
	cfg := mw.Session.ConfigSnapshot()

	// 1. Identity & Mentions (Add/Remove chip lists, no comma-separated strings or @ required)
	myUsernames := parseScopedIdentities(cfg.Identity.MyUsernames)
	priorityUsers := parseScopedIdentities(cfg.Identity.PriorityChatters)
	ignoredUsers := parseScopedIdentities(cfg.Identity.IgnoredChatters)

	myUserAddBar, myUsersListBox, flushMyUser := buildScopedIdentityEditor(
		mw,
		&myUsernames,
		scopedListEditorConfig{
			platOptions:  []string{"All Platforms", "Twitch", "YouTube", "Kick", "TikTok"},
			defaultPlat:  "All Platforms",
			placeholder:  "Enter username...",
			addLabel:     "Add",
			addTip:       "Add your username for the selected platform",
			emptyText:    "No usernames added yet.",
			cols:         2,
			showAllBadge: true,
		},
	)
	priorityAddBar, priorityListBox, flushPriority := buildScopedIdentityEditor(
		mw,
		&priorityUsers,
		scopedListEditorConfig{
			platOptions:  []string{"All Platforms", "Twitch", "YouTube", "Kick", "TikTok"},
			defaultPlat:  "All Platforms",
			placeholder:  "Enter username...",
			addLabel:     "Add",
			addTip:       "Add Priority VIP / Friend username",
			emptyText:    "No VIPs or friends added yet.",
			cols:         1,
			showAllBadge: true,
		},
	)
	ignoredAddBar, ignoredListBox, flushIgnored := buildScopedIdentityEditor(
		mw,
		&ignoredUsers,
		scopedListEditorConfig{
			platOptions:  []string{"All Platforms", "Twitch", "YouTube", "Kick", "TikTok"},
			defaultPlat:  "All Platforms",
			placeholder:  "Enter username...",
			addLabel:     "Add",
			addTip:       "Add muted chatter username",
			emptyText:    "No muted chatters added yet.",
			cols:         1,
			showAllBadge: true,
		},
	)

	// 2. Audio Output & Voice Packs
	dlgDevOptions, dlgDevMap, dlgSelectedDev := mw.enumerateDeviceOptions(cfg.Audio.OutputDeviceID)
	dlgDeviceSel := widget.NewSelect(dlgDevOptions, nil)
	dlgDeviceSel.SetSelected(dlgSelectedDev)
	dlgDeviceRefreshBtn := mw.newTipBtn("Refresh", theme.ViewRefreshIcon(), "Refresh audio output device list", func() {
		opts, m, sel := mw.enumerateDeviceOptions(dlgDevMap[dlgDeviceSel.Selected])
		dlgDevMap = m
		dlgDeviceSel.Options = opts
		dlgDeviceSel.SetSelected(sel)
		dlgDeviceSel.Refresh()
	})
	dlgDeviceRefreshBtn.Importance = widget.MediumImportance

	modelDir := resolveModelDir()
	enabledSet := make(map[string]bool)
	for _, m := range cfg.Audio.EffectiveEnabledModels() {
		enabledSet[m] = true
	}

	modelChecks := make(map[string]*widget.Check, len(tts.AllModelFamilies))
	modelBadges := make(map[string]*pillBadgeWidget, len(tts.AllModelFamilies))
	modelRows := newTightVBox(1)
	modelUpdateStatuses := tts.InspectAllLocalModelStatuses(modelDir, cfg.Audio.UseGPU)

	syncPackBadge := func(spec tts.ModelFamilySpec, badge *pillBadgeWidget) {
		if badge == nil {
			return
		}
		st, hasSt := modelUpdateStatuses[spec.ID]
		if !hasSt {
			st = tts.InspectLocalModelStatus(modelDir, spec.ID, cfg.Audio.UseGPU)
		}
		installed := tts.IsModelFamilyInstalled(modelDir, spec.ID, cfg.Audio.UseGPU)
		if spec.ID == tts.ModelKokoro || spec.ID == tts.ModelKokoroIntl {
			installed = tts.IsKokoroInstalledForMode(modelDir, cfg.Audio.UseGPU)
		}
		switch {
		case st.UpdateAvailable:
			lbl := fmt.Sprintf("Update (~%d MB)", spec.DownloadSizeMB)
			if spec.ID == tts.ModelKokoroIntl {
				lbl = "Update Available"
			}
			badge.SetPill(lbl, color.NRGBA{R: 0x78, G: 0x35, B: 0x0F, A: 0xFF}, color.NRGBA{R: 0xFD, G: 0xE6, B: 0x8A, A: 0xFF})
		case installed:
			badge.SetPill("Installed", color.NRGBA{R: 0x06, G: 0x4E, B: 0x3B, A: 0xFF}, color.NRGBA{R: 0x6E, G: 0xE7, B: 0xB7, A: 0xFF})
		default:
			badge.SetPill(fmt.Sprintf("Download ~%d MB", spec.DownloadSizeMB), color.NRGBA{R: 0x33, G: 0x41, B: 0x55, A: 0xFF}, color.NRGBA{R: 0xE2, G: 0xE8, B: 0xF0, A: 0xFF})
		}
	}

	var syncAutoBlendUI func(count int)

	for _, spec := range tts.AllModelFamilies {
		famSpec := spec
		chk := widget.NewCheck(famSpec.ShortName, func(_ bool) {
			if syncAutoBlendUI != nil {
				syncAutoBlendUI(-1)
			}
		})
		chk.SetChecked(enabledSet[famSpec.ID])
		modelChecks[famSpec.ID] = chk

		badge := newPillBadgeWidget()
		syncPackBadge(famSpec, badge)
		modelBadges[famSpec.ID] = badge

		summaryLbl := widget.NewLabel(packShortSummary(famSpec))
		summaryLbl.Truncation = fyne.TextTruncateEllipsis
		row := container.NewBorder(nil, nil, chk, container.NewCenter(badge), summaryLbl)
		modelRows.Add(row)
	}

	packStatusLbl := widget.NewLabel("Shared with TownCrier · " + formatModelDirDisplay(modelDir))
	packStatusLbl.Truncation = fyne.TextTruncateEllipsis
	packProgress := widget.NewProgressBar()
	packProgress.Hide()

	voiceLabels, labelToVoiceID := availableVoiceOptions(cfg, mw.Session.Engine())
	defaultVoiceSel := widget.NewSelect(voiceLabels, nil)
	defaultVoiceSel.SetSelected(tts.VoiceDisplayName(cfg.Audio.DefaultVoice))

	previewDefaultBtn := mw.newTipBtn("Preview Voice", theme.MediaPlayIcon(), "Synthesize and play a sample with the selected default voice", func() {
		vid := labelToVoiceID[defaultVoiceSel.Selected]
		if vid == "" {
			vid = tts.VoiceIDFromLabel(defaultVoiceSel.Selected)
		}
		mw.Session.PreviewVoice(vid, "Hello from Hearsay! Ready to read live chat aloud.")
	})
	previewDefaultBtn.Importance = widget.MediumImportance

	chatterVoiceMap := make(map[string]string)
	if cfg.Identity.ChatterVoices != nil {
		maps.Copy(chatterVoiceMap, cfg.Identity.ChatterVoices)
	}
	chatterSpeedMap := make(map[string]float64)
	if cfg.Identity.ChatterSpeeds != nil {
		maps.Copy(chatterSpeedMap, cfg.Identity.ChatterSpeeds)
	}
	chatterAssignUserEntry := widget.NewEntry()
	chatterAssignUserEntry.SetPlaceHolder("Username (e.g. mocomade)")
	chatterAssignVoiceSel := widget.NewSelect(voiceLabels, nil)
	if len(voiceLabels) > 0 {
		chatterAssignVoiceSel.SetSelected(voiceLabels[0])
	}
	chatterSpeedLbl := widget.NewLabel("Speed: 1.00x")
	chatterSpeedSld := widget.NewSlider(0.5, 2.0)
	chatterSpeedSld.Step = 0.05
	chatterSpeedSld.SetValue(1.0)
	chatterSpeedSld.OnChanged = func(val float64) {
		chatterSpeedLbl.SetText(fmt.Sprintf("Speed: %.2fx", val))
	}
	chatterListBox := container.NewVBox()

	var rebuildChatterVoiceRows func()
	rebuildChatterVoiceRows = func() {
		chatterListBox.RemoveAll()
		keySet := make(map[string]struct{}, len(chatterVoiceMap)+len(chatterSpeedMap))
		for k := range chatterVoiceMap {
			keySet[k] = struct{}{}
		}
		for k := range chatterSpeedMap {
			keySet[k] = struct{}{}
		}
		keys := slices.Sorted(maps.Keys(keySet))
		if len(keys) == 0 {
			chatterListBox.Add(widget.NewLabelWithStyle("No custom chatter voice assignments yet.", fyne.TextAlignLeading, fyne.TextStyle{Italic: true}))
		} else {
			for _, u := range keys {
				uname := u
				vid := chatterVoiceMap[uname]
				mult := chatterSpeedMap[uname]
				if mult <= 0 {
					mult = 1.0
				}
				voiceText := "(Auto Hash Voice)"
				if strings.TrimSpace(vid) != "" {
					voiceText = tts.VoiceDisplayName(vid)
				}
				rowText := fmt.Sprintf("%s → %s  •  %.2fx", uname, voiceText, mult)
				if cfg.Audio.DefaultSpeed > 0 && math.Abs(cfg.Audio.DefaultSpeed-1.0) >= 0.005 {
					eff := min(max(cfg.Audio.DefaultSpeed*mult, 0.25), 3.0)
					rowText = fmt.Sprintf("%s → %s  •  %.2fx (%.2fx effective)", uname, voiceText, mult, eff)
				}
				lbl := widget.NewLabel(rowText)
				lbl.Truncation = fyne.TextTruncateEllipsis
				testBtn := mw.newTipBtn("", theme.MediaPlayIcon(), "Preview voice for "+uname, func() {
					mw.Session.PreviewVoiceWithSpeed(vid, mult, fmt.Sprintf("Hello, this is %s speaking in chat!", uname))
				})
				testBtn.Importance = widget.MediumImportance
				delBtn := mw.newTipBtn("", theme.DeleteIcon(), "Remove custom voice & speed for "+uname, func() {
					delete(chatterVoiceMap, uname)
					delete(chatterSpeedMap, uname)
					rebuildChatterVoiceRows()
				})
				delBtn.Importance = widget.MediumImportance
				chatterListBox.Add(container.NewBorder(nil, nil, nil, container.NewHBox(testBtn, delBtn), lbl))
			}
		}
		chatterListBox.Refresh()
	}
	rebuildChatterVoiceRows()

	addChatterVoiceBtn := mw.newTipBtn("Add", theme.ContentAddIcon(), "Assign selected voice and speed multiplier to this username", func() {
		u := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(chatterAssignUserEntry.Text), "@"))
		if u == "" {
			return
		}
		vid := labelToVoiceID[chatterAssignVoiceSel.Selected]
		if vid == "" {
			vid = tts.VoiceIDFromLabel(chatterAssignVoiceSel.Selected)
		}
		chatterVoiceMap[u] = vid
		if math.Abs(chatterSpeedSld.Value-1.0) < 0.005 {
			delete(chatterSpeedMap, u)
		} else {
			chatterSpeedMap[u] = chatterSpeedSld.Value
		}
		chatterAssignUserEntry.SetText("")
		chatterSpeedSld.SetValue(1.0)
		rebuildChatterVoiceRows()
	})
	addChatterVoiceBtn.Importance = widget.MediumImportance

	disabledChatterVoices := slices.Clone(cfg.Audio.DisabledChatterVoices)
	permittedVoicesLbl := widget.NewLabel(formatPermittedVoicesSummary(cfg.Audio.EffectiveEnabledModels(), disabledChatterVoices))

	checkPackUpdatesBtn := mw.newTipBtn("Check Updates", theme.ViewRefreshIcon(), "Check GitHub Releases for updated neural TTS voice model weights", nil)
	checkPackUpdatesBtn.Importance = widget.MediumImportance
	updatePacksBtn := mw.newTipBtn("Update Models", theme.UploadIcon(), "Download and install updated voice model packs", nil)
	updatePacksBtn.Importance = widget.HighImportance

	syncUpdateBtnState := func() {
		outdated := tts.OutdatedModelFamilies(modelUpdateStatuses)
		if len(outdated) > 0 {
			updatePacksBtn.SetText(fmt.Sprintf("Update Models (%d)", len(outdated)))
			updatePacksBtn.Enable()
		} else {
			updatePacksBtn.SetText("Update Models")
			updatePacksBtn.Disable()
		}
	}
	syncUpdateBtnState()

	checkPackUpdatesBtn.OnTapped = func() {
		checkPackUpdatesBtn.Disable()
		packStatusLbl.SetText("Checking GitHub Releases for voice model updates...")
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			statuses, err := tts.CheckModelUpdates(ctx, modelDir, mw.Session.ConfigSnapshot().Audio.UseGPU)
			fyne.Do(func() {
				checkPackUpdatesBtn.Enable()
				modelUpdateStatuses = statuses
				outdated := tts.OutdatedModelFamilies(statuses)
				for _, spec := range tts.AllModelFamilies {
					syncPackBadge(spec, modelBadges[spec.ID])
				}
				syncUpdateBtnState()
				if err != nil && len(outdated) == 0 {
					packStatusLbl.SetText("Could not check remote voice updates: " + err.Error())
					return
				}
				if len(outdated) > 0 {
					names := make([]string, 0, len(outdated))
					for _, id := range outdated {
						if spec, ok := tts.ModelSpecByID(id); ok {
							names = append(names, spec.ShortName)
						} else {
							names = append(names, id)
						}
					}
					packStatusLbl.SetText(fmt.Sprintf("%d voice model update(s) available: %s", len(outdated), strings.Join(names, ", ")))
				} else {
					packStatusLbl.SetText("✓ All installed voice model packs are up to date.")
				}
			})
		}()
	}

	updatePacksBtn.OnTapped = func() {
		outdated := tts.OutdatedModelFamilies(modelUpdateStatuses)
		if len(outdated) == 0 {
			return
		}
		updatePacksBtn.Disable()
		checkPackUpdatesBtn.Disable()
		packProgress.SetValue(0)
		packProgress.Show()
		packStatusLbl.SetText("Updating outdated voice packs...")

		go func() {
			err := mw.Session.UpdateModelFamilies(modelDir, outdated, func(modelName string, pct float64) {
				fyne.Do(func() {
					packStatusLbl.SetText(fmt.Sprintf("Updating %s (%.0f%%)...", modelName, pct*100))
					packProgress.SetValue(pct)
				})
			})
			fyne.Do(func() {
				checkPackUpdatesBtn.Enable()
				packProgress.Hide()
				if err != nil {
					syncUpdateBtnState()
					packStatusLbl.SetText("Error updating voice packs: " + err.Error())
					return
				}
				updatedCfg := mw.Session.ConfigSnapshot()
				modelUpdateStatuses = tts.InspectAllLocalModelStatuses(modelDir, updatedCfg.Audio.UseGPU)
				for _, spec := range tts.AllModelFamilies {
					syncPackBadge(spec, modelBadges[spec.ID])
				}
				syncUpdateBtnState()
				voiceLabels, labelToVoiceID = availableVoiceOptions(updatedCfg, mw.Session.Engine())
				defaultVoiceSel.Options = voiceLabels
				defaultVoiceSel.Refresh()
				chatterAssignVoiceSel.Options = voiceLabels
				if len(voiceLabels) > 0 {
					chatterAssignVoiceSel.SetSelected(voiceLabels[0])
				}
				chatterAssignVoiceSel.Refresh()
				permittedVoicesLbl.SetText(formatPermittedVoicesSummary(updatedCfg.Audio.EffectiveEnabledModels(), disabledChatterVoices))
				packStatusLbl.SetText("✓ Voice model packs updated to latest release!")
			})
		}()
	}

	applyPacksBtn := mw.newTipBtn("Apply Selected Packs", theme.DownloadIcon(), "Download any missing selected model packs and hot-reload the TTS engine", nil)
	applyPacksBtn.Importance = widget.MediumImportance
	applyPacksBtn.OnTapped = func() {
		var selectedModels []string
		for _, spec := range tts.AllModelFamilies {
			if c, ok := modelChecks[spec.ID]; ok && c.Checked {
				selectedModels = append(selectedModels, spec.ID)
			}
		}
		if len(selectedModels) == 0 {
			selectedModels = []string{tts.ModelSupertonic}
			if c, ok := modelChecks[tts.ModelSupertonic]; ok {
				c.SetChecked(true)
			}
		}
		prevModels := slices.Clone(mw.Session.ConfigSnapshot().Audio.EffectiveEnabledModels())
		_ = mw.Session.UpdateConfig(func(c *config.Config) {
			c.Audio.OutputDeviceID = dlgDevMap[dlgDeviceSel.Selected]
			c.Audio.EnabledModels = selectedModels
		})
		applyPacksBtn.Disable()
		packProgress.SetValue(0)
		packProgress.Show()
		packStatusLbl.SetText("Downloading / initializing voice packs...")

		go func() {
			err := mw.Session.ReloadEngine(modelDir, func(modelName string, pct float64) {
				fyne.Do(func() {
					packStatusLbl.SetText(fmt.Sprintf("Downloading %s (%.0f%%)...", modelName, pct*100))
					packProgress.SetValue(pct)
				})
			})
			fyne.Do(func() {
				applyPacksBtn.Enable()
				packProgress.Hide()
				if err != nil {
					_ = mw.Session.UpdateConfig(func(c *config.Config) {
						c.Audio.EnabledModels = prevModels
					})
					packStatusLbl.SetText("Error loading voice packs: " + err.Error())
					return
				}
				updatedCfg := mw.Session.ConfigSnapshot()
				for _, spec := range tts.AllModelFamilies {
					syncPackBadge(spec, modelBadges[spec.ID])
				}
				voiceLabels, labelToVoiceID = availableVoiceOptions(updatedCfg, mw.Session.Engine())
				defaultVoiceSel.Options = voiceLabels
				defaultVoiceSel.Refresh()
				chatterAssignVoiceSel.Options = voiceLabels
				if len(voiceLabels) > 0 {
					chatterAssignVoiceSel.SetSelected(voiceLabels[0])
				}
				chatterAssignVoiceSel.Refresh()
				permittedVoicesLbl.SetText(formatPermittedVoicesSummary(updatedCfg.Audio.EffectiveEnabledModels(), disabledChatterVoices))
				packStatusLbl.SetText(fmt.Sprintf("Loaded %d total voices across %d pack(s)!", len(voiceLabels), len(selectedModels)))
			})
		}()
	}

	// 3. Coalescence, Chat Rules & Crowd Control
	currentSelectedModels := func() []string {
		var sel []string
		for _, spec := range tts.AllModelFamilies {
			if c, ok := modelChecks[spec.ID]; ok && c.Checked {
				sel = append(sel, spec.ID)
			}
		}
		if len(sel) == 0 {
			return cfg.Audio.EffectiveEnabledModels()
		}
		return sel
	}

	avoidReservedCk := widget.NewCheck("Avoid default & override voices for newcomers", nil)
	avoidReservedCk.SetChecked(cfg.Audio.AvoidReservedChatterVoices)

	autoBlendValLbl := widget.NewLabel("")
	autoBlendValLbl.Truncation = fyne.TextTruncateEllipsis

	autoBlendSlider := widget.NewSlider(0, float64(tcConfig.MaxAutoBlendCount))
	autoBlendSlider.Step = float64(tcConfig.AutoBlendStep)
	autoBlendSlider.SetValue(float64(tcConfig.NormalizeAutoBlendCount(cfg.Audio.AutoBlendCount)))

	var hashVoicesCk *widget.Check
	var viewAutoBlendsBtn *TooltipButton
	syncAutoBlendUI = func(count int) {
		if count < 0 {
			count = tcConfig.NormalizeAutoBlendCount(int(math.Round(autoBlendSlider.Value)))
		}
		models := currentSelectedModels()
		hasBlendable := tts.HasBlendCapableModel(models)
		hashOn := hashVoicesCk != nil && hashVoicesCk.Checked

		switch {
		case !hasBlendable:
			autoBlendValLbl.SetText("Unavailable (enable Kokoro or Supertonic)")
		case count <= 0:
			autoBlendValLbl.SetText("0 (Off)")
		default:
			actual, ramMB, diskMB := tts.EstimateAutoBlendFootprint(models, disabledChatterVoices, count)
			switch {
			case actual <= 0:
				autoBlendValLbl.SetText("0 (no blendable pairs)")
			case !hashOn:
				autoBlendValLbl.SetText(fmt.Sprintf("%d voices (~%.1f MB RAM, ~%.1f MB disk) [inactive]", actual, ramMB, diskMB))
			default:
				autoBlendValLbl.SetText(fmt.Sprintf("%d voices (~%.1f MB RAM, ~%.1f MB disk)", actual, ramMB, diskMB))
			}
		}

		if hashOn && hasBlendable {
			autoBlendSlider.Enable()
		} else {
			autoBlendSlider.Disable()
		}
		if viewAutoBlendsBtn != nil {
			if hashOn && hasBlendable && count > 0 {
				viewAutoBlendsBtn.Enable()
			} else {
				viewAutoBlendsBtn.Disable()
			}
		}
	}

	viewAutoBlendsBtn = mw.newTipBtn("View Blends...", theme.VisibilityIcon(), "Inspect and preview the generated pre-compiled blended voices", func() {
		cnt := tcConfig.NormalizeAutoBlendCount(int(math.Round(autoBlendSlider.Value)))
		showAutoBlendsDialog(
			mw.Window,
			currentSelectedModels(),
			disabledChatterVoices,
			cnt,
			func(vid string) {
				mw.Session.PreviewVoice(vid, "Hello from Hearsay! Ready to read live chat aloud.")
			},
		)
	})
	viewAutoBlendsBtn.Importance = widget.MediumImportance

	autoBlendSlider.OnChanged = func(val float64) {
		syncAutoBlendUI(tcConfig.NormalizeAutoBlendCount(int(math.Round(val))))
	}

	permittedVoicesBtn := mw.newTipBtn("Select Voices...", theme.ListIcon(), "Choose which voices are permitted for automatic chatter voice assignment", func() {
		showPermittedVoicesDialog(
			mw.Window,
			currentSelectedModels(),
			disabledChatterVoices,
			func(vid string) {
				mw.Session.PreviewVoice(vid, "Hello from Hearsay! Ready to read live chat aloud.")
			},
			func(updatedDisabled []string) {
				disabledChatterVoices = slices.Clone(updatedDisabled)
				permittedVoicesLbl.SetText(formatPermittedVoicesSummary(currentSelectedModels(), disabledChatterVoices))
				syncAutoBlendUI(-1)
			},
		)
	})
	permittedVoicesBtn.Importance = widget.MediumImportance

	unknownGenderSel := widget.NewSelect(unknownGenderOptions, nil)
	unknownGenderSel.SetSelected(unknownGenderPolicyToLabel(cfg.Audio.UnknownGenderPolicy))

	smartGenderCk := widget.NewCheck("Smart gender voice matching", func(b bool) {
		if b {
			unknownGenderSel.Enable()
		} else {
			unknownGenderSel.Disable()
		}
	})
	smartGenderCk.SetChecked(cfg.Audio.SmartGenderVoices)

	hashVoicesCk = widget.NewCheck("Auto-assign unique neural voice per chatter", func(b bool) {
		if b {
			smartGenderCk.Enable()
			permittedVoicesBtn.Enable()
			avoidReservedCk.Enable()
			if smartGenderCk.Checked {
				unknownGenderSel.Enable()
			} else {
				unknownGenderSel.Disable()
			}
		} else {
			smartGenderCk.Disable()
			unknownGenderSel.Disable()
			permittedVoicesBtn.Disable()
			avoidReservedCk.Disable()
		}
		syncAutoBlendUI(-1)
	})
	hashVoicesCk.SetChecked(cfg.Audio.HashChatterVoices)
	if !cfg.Audio.HashChatterVoices {
		smartGenderCk.Disable()
		unknownGenderSel.Disable()
		permittedVoicesBtn.Disable()
		avoidReservedCk.Disable()
	} else if !cfg.Audio.SmartGenderVoices {
		unknownGenderSel.Disable()
	}
	syncAutoBlendUI(-1)

	speakSwitchCk := widget.NewCheck("Announce channel on switch", nil)
	speakSwitchCk.SetChecked(cfg.Audio.SpeakChannelOnSwitch)

	speakNamesCk := widget.NewCheck("Speak chatter usernames", nil)
	speakNamesCk.SetChecked(cfg.Audio.SpeakNames)

	naturalizeNamesCk := widget.NewCheck("Naturalize usernames", nil)
	naturalizeNamesCk.SetChecked(cfg.Audio.NaturalizeNames)

	coalesceSel := widget.NewSelect(coalesceOptions, nil)
	coalesceSel.SetSelected(coalesceSecToLabel(cfg.Audio.CoalesceSeconds))

	dedupeEmotesCk := widget.NewCheck("Deduplicate repeated emotes", nil)
	dedupeEmotesCk.SetChecked(cfg.Audio.DeduplicateEmotes)

	stripEmotePrefixesCk := widget.NewCheck("Strip Twitch emote prefixes", nil)
	stripEmotePrefixesCk.SetChecked(cfg.Audio.StripEmotePrefixes)

	syncEmoteSubChecks := func(speakOn bool) {
		if speakOn {
			dedupeEmotesCk.Enable()
			stripEmotePrefixesCk.Enable()
		} else {
			dedupeEmotesCk.Disable()
			stripEmotePrefixesCk.Disable()
		}
	}
	syncEmoteSubChecks(cfg.Audio.SpeakEmotes)

	speakEmotesCk := widget.NewCheck("Speak emote & emoji names", func(checked bool) {
		syncEmoteSubChecks(checked)
	})
	speakEmotesCk.SetChecked(cfg.Audio.SpeakEmotes)

	dupWordsSel := widget.NewSelect(duplicateWordsOptions, nil)
	dupWordsSel.SetSelected(dupWordsToLabel(cfg.Audio.MaxDuplicateWords))

	stripZalgoCk := widget.NewCheck("Strip Zalgo diacritics", nil)
	stripZalgoCk.SetChecked(cfg.Audio.StripZalgo)

	stripASCIIArtCk := widget.NewCheck("Strip ASCII / Braille art", nil)
	stripASCIIArtCk.SetChecked(cfg.Audio.StripASCIIArt)

	earconsCk := widget.NewCheck("Play spatial earcons", nil)
	earconsCk.SetChecked(cfg.Audio.EarconsEnabled)

	showChannelIconsCk := widget.NewCheck("Compact channel icons in log", nil)
	showChannelIconsCk.SetChecked(cfg.Accessibility.ShowChannelIcons)

	cooldownEntry := widget.NewEntry()
	cooldownEntry.SetText(strconv.Itoa(cfg.Crowd.ChatterCooldownSec))

	pacingEntry := widget.NewEntry()
	pacingEntry.SetText(strconv.Itoa(cfg.Crowd.GlobalPacingMs))

	ignoreKnownBotsCk := widget.NewCheck("Ignore known stream bots", nil)
	ignoreKnownBotsCk.SetChecked(cfg.Crowd.IgnoreKnownBots)

	botPrefixes := slices.Clone(cfg.Crowd.EffectiveBotCommandPrefixes())
	botPrefixEntry := widget.NewEntry()
	botPrefixEntry.SetPlaceHolder("Prefix (e.g. !)")
	botPrefixesBox := container.NewHBox()
	var botPrefixRmBtns []*widget.Button

	var rebuildBotPrefixes func()
	addBotPrefixBtn := mw.newTipBtn("Add", theme.ContentAddIcon(), "Add bot command prefix", nil)
	addBotPrefixBtn.Importance = widget.MediumImportance

	syncBotPrefixControls := func(enabled bool) {
		if enabled {
			botPrefixEntry.Enable()
			addBotPrefixBtn.Enable()
			for _, b := range botPrefixRmBtns {
				b.Enable()
			}
		} else {
			botPrefixEntry.Disable()
			addBotPrefixBtn.Disable()
			for _, b := range botPrefixRmBtns {
				b.Disable()
			}
		}
	}

	ignoreBotCmdsCk := widget.NewCheck("Ignore bot commands", func(b bool) {
		syncBotPrefixControls(b)
	})
	ignoreBotCmdsCk.SetChecked(cfg.Crowd.IgnoreBotCommands)

	rebuildBotPrefixes = func() {
		botPrefixesBox.RemoveAll()
		botPrefixRmBtns = botPrefixRmBtns[:0]
		if len(botPrefixes) == 0 {
			botPrefixesBox.Add(widget.NewLabel("Default: !"))
		} else {
			for i, p := range botPrefixes {
				idx := i
				chip, rmBtn := newCompactTagChip(p, func() {
					botPrefixes = slices.Delete(botPrefixes, idx, idx+1)
					rebuildBotPrefixes()
				})
				if !ignoreBotCmdsCk.Checked {
					rmBtn.Disable()
				}
				botPrefixRmBtns = append(botPrefixRmBtns, rmBtn)
				botPrefixesBox.Add(chip)
			}
		}
		botPrefixesBox.Refresh()
	}

	flushBotPrefix := func() {
		trimmed := strings.TrimSpace(botPrefixEntry.Text)
		if trimmed == "" {
			return
		}
		botPrefixes = addUniqueListItem(botPrefixes, trimmed, false)
		botPrefixEntry.SetText("")
		rebuildBotPrefixes()
	}
	addBotPrefixBtn.OnTapped = flushBotPrefix
	botPrefixEntry.OnSubmitted = func(_ string) { flushBotPrefix() }
	rebuildBotPrefixes()
	syncBotPrefixControls(cfg.Crowd.IgnoreBotCommands)

	skipSpamCk := widget.NewCheck("Skip 1-word hype spam", nil)
	skipSpamCk.SetChecked(cfg.Crowd.SkipShortSpam)

	dedupeCopypastaCk := widget.NewCheck("Suppress copypasta waves", nil)
	dedupeCopypastaCk.SetChecked(cfg.Crowd.DeduplicateCopypasta)

	speakNoTextCk := widget.NewCheck("Speak no-text events", nil)
	speakNoTextCk.SetChecked(cfg.Crowd.SpeakNoTextEvents)

	// 4. Translation & Hotkeys
	transEnabledCk := widget.NewCheck("Automatically translate foreign-language chat messages", nil)
	transEnabledCk.SetChecked(cfg.Translation.Enabled)

	targetLangEntry := widget.NewEntry()
	targetLangEntry.SetPlaceHolder("en, es, fr, de, ja...")
	targetLangEntry.SetText(cfg.Translation.TargetLang)

	ignorePhrasesDesc := newSubtleLabel("Ignored Phrases (never translate). Supports (hi, hello) nana expansion and stretched-letter matching:")

	ignorePhrasesPreviewLbl := widget.NewLabel("")
	ignorePhrasesPreviewLbl.Wrapping = fyne.TextWrapWord

	ignorePhrases := slices.Clone(cfg.Translation.IgnorePhrases)
	ignorePhraseEntry := widget.NewEntry()
	ignorePhraseEntry.SetPlaceHolder("Pattern (e.g. (hi, hello) nana)")
	ignorePhrasesListBox := newTightVBox(4)

	updateIgnorePhrasesPreview := func() {
		if len(ignorePhrases) == 0 {
			ignorePhrasesPreviewLbl.SetText("0 patterns configured.")
			return
		}
		expanded := translate.ExpandIgnorePhrases(ignorePhrases)
		ignorePhrasesPreviewLbl.SetText(fmt.Sprintf("%d pattern(s) → expands to %d phrase(s).", len(ignorePhrases), len(expanded)))
	}

	var rebuildIgnorePhrases func()
	rebuildIgnorePhrases = func() {
		ignorePhrasesListBox.RemoveAll()
		if len(ignorePhrases) == 0 {
			ignorePhrasesListBox.Add(newSubtleLabel("No ignored phrases added yet."))
		} else {
			for i, pat := range ignorePhrases {
				idx := i
				chip, _ := newRemovableChip(nil, "", pat, func() {
					ignorePhrases = slices.Delete(ignorePhrases, idx, idx+1)
					rebuildIgnorePhrases()
				})
				ignorePhrasesListBox.Add(chip)
			}
		}
		updateIgnorePhrasesPreview()
		ignorePhrasesListBox.Refresh()
	}

	flushIgnorePhrase := func() {
		trimmed := strings.TrimSpace(ignorePhraseEntry.Text)
		if trimmed == "" {
			return
		}
		ignorePhrases = addUniqueListItem(ignorePhrases, trimmed, true)
		ignorePhraseEntry.SetText("")
		rebuildIgnorePhrases()
	}
	addIgnorePhraseBtn := mw.newTipBtn("Add", theme.ContentAddIcon(), "Add ignored translation phrase pattern", flushIgnorePhrase)
	addIgnorePhraseBtn.Importance = widget.MediumImportance
	ignorePhraseEntry.OnSubmitted = func(_ string) { flushIgnorePhrase() }
	rebuildIgnorePhrases()

	hkPauseEntry := widget.NewEntry()
	hkPauseEntry.SetText(cfg.Accessibility.Hotkeys.PauseResume)
	hkSkipEntry := widget.NewEntry()
	hkSkipEntry.SetText(cfg.Accessibility.Hotkeys.SkipCurrent)
	hkReplayEntry := widget.NewEntry()
	hkReplayEntry.SetText(cfg.Accessibility.Hotkeys.ReplayLast)
	hkPanicEntry := widget.NewEntry()
	hkPanicEntry.SetText(cfg.Accessibility.Hotkeys.PanicMute)

	myUsersDesc := newSubtleLabel("Your own messages are muted; mentions to you chime and bypass Crowd Control (no @ needed).")
	priorityDesc := newSubtleLabel("Always spoken; bypasses Crowd Control.")
	ignoredDesc := newSubtleLabel("Never spoken aloud.")

	checkUpdatesOnStartupCk := widget.NewCheck("Check for updates automatically on startup", nil)
	checkUpdatesOnStartupCk.SetChecked(cfg.Update.CheckOnStartup)
	updateStatusLbl := widget.NewLabel("")
	updateStatusLbl.Wrapping = fyne.TextWrapWord
	checkUpdatesNowBtn := widget.NewButtonWithIcon("Check for Updates Now", theme.ViewRefreshIcon(), func() {
		TriggerManualUpdateCheck(mw.Window, mw.Session, func(msg string) {
			updateStatusLbl.SetText(msg)
		})
	})

	hc := cfg.Accessibility.HighContrast
	voicesSelectionCard := newCompactSurfaceCard(newTightVBox(4,
		widget.NewLabelWithStyle("Voice Selection & Auto-Assignment", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		container.NewBorder(nil, nil, newMinWidth(118, widget.NewLabel("Audio Output:")), newMinWidth(136, dlgDeviceRefreshBtn), dlgDeviceSel),
		container.NewBorder(nil, nil, newMinWidth(118, widget.NewLabel("Default Voice:")), newMinWidth(136, previewDefaultBtn), defaultVoiceSel),
		container.NewGridWithColumns(2, hashVoicesCk, smartGenderCk),
		avoidReservedCk,
		container.NewBorder(nil, nil, newMinWidth(118, widget.NewLabel("Unknown Gender:")), nil, newMinWidth(200, unknownGenderSel)),
		container.NewBorder(nil, nil, newMinWidth(118, widget.NewLabel("Voice Pool:")), newMinWidth(136, permittedVoicesBtn), permittedVoicesLbl),
		container.NewBorder(nil, nil, newMinWidth(118, widget.NewLabel("Blended Pool:")), container.NewHBox(newMinWidth(210, autoBlendValLbl), newHSpacer(4), viewAutoBlendsBtn), autoBlendSlider),
	), hc)

	voicePacksCard := newCompactSurfaceCard(newTightVBox(4,
		widget.NewLabelWithStyle("Neural TTS Voice Model Packs (Shared with TownCrier)", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		modelRows,
		container.NewGridWithColumns(3, applyPacksBtn, checkPackUpdatesBtn, updatePacksBtn),
		packProgress,
		packStatusLbl,
	), hc)

	coalescenceCard := newCompactSurfaceCard(newTightVBox(4,
		widget.NewLabelWithStyle("Speech Coalescence & Formatting", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		container.NewGridWithColumns(2,
			speakNamesCk, naturalizeNamesCk,
			speakSwitchCk, earconsCk,
			stripZalgoCk, stripASCIIArtCk,
			showChannelIconsCk,
		),
		speakEmotesCk,
		insetPad(0, 0, 0, 22, container.NewGridWithColumns(2, dedupeEmotesCk, stripEmotePrefixesCk)),
		newWeightedTwoCol(0.50, 14,
			container.NewBorder(nil, nil, widget.NewLabel("Coalesce Window:"), nil, coalesceSel),
			container.NewBorder(nil, nil, widget.NewLabel("Max Repeat Words:"), nil, dupWordsSel),
		),
	), hc)

	crowdControlCard := newCompactSurfaceCard(newTightVBox(4,
		widget.NewLabelWithStyle("Crowd Control & Pacing", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		container.NewGridWithColumns(2,
			ignoreKnownBotsCk, skipSpamCk,
			dedupeCopypastaCk, speakNoTextCk,
		),
		widget.NewSeparator(),
		container.NewBorder(nil, nil, ignoreBotCmdsCk, addBotPrefixBtn, container.NewBorder(nil, nil, newHSpacer(10), nil, botPrefixEntry)),
		insetPad(0, 0, 2, 0, container.NewBorder(nil, nil, widget.NewLabel("Active Prefixes:"), nil, botPrefixesBox)),
		widget.NewSeparator(),
		newWeightedTwoCol(0.50, 14,
			container.NewBorder(nil, nil, widget.NewLabel("Chatter Cooldown (s):"), nil, cooldownEntry),
			container.NewBorder(nil, nil, widget.NewLabel("Global Pacing (ms):"), nil, pacingEntry),
		),
	), hc)

	priorityCol := newTightVBox(2,
		widget.NewLabelWithStyle("Priority VIPs / Friends", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		priorityDesc,
		priorityAddBar,
		priorityListBox,
	)
	mutedCol := newTightVBox(2,
		widget.NewLabelWithStyle("Muted Chatters", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		ignoredDesc,
		ignoredAddBar,
		ignoredListBox,
	)

	identityCard := newCompactSurfaceCard(newTightVBox(4,
		newTightVBox(2,
			widget.NewLabelWithStyle("My Username(s)", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
			myUsersDesc,
			myUserAddBar,
			myUsersListBox,
		),
		widget.NewSeparator(),
		newWeightedTwoCol(0.50, 14, priorityCol, mutedCol),
	), hc)

	chatterOverridesCard := newCompactSurfaceCard(newTightVBox(3,
		widget.NewLabelWithStyle("Custom Chatter Voice & Speed Overrides", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		newWeightedTwoCol(0.35, 10, chatterAssignUserEntry, chatterAssignVoiceSel),
		container.NewBorder(nil, nil, chatterSpeedLbl, addChatterVoiceBtn, chatterSpeedSld),
		chatterListBox,
	), hc)

	translationCard := newCompactSurfaceCard(newTightVBox(4,
		widget.NewLabelWithStyle("Translation & Ignored Phrases", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		transEnabledCk,
		container.NewBorder(nil, nil, widget.NewLabel("Target Language (ISO-639-1):"), nil, targetLangEntry),
		ignorePhrasesDesc,
		container.NewBorder(nil, nil, nil, addIgnorePhraseBtn, ignorePhraseEntry),
		ignorePhrasesListBox,
		ignorePhrasesPreviewLbl,
	), hc)

	hotkeysCard := newCompactSurfaceCard(container.NewVBox(
		widget.NewLabelWithStyle("Global Hotkeys (e.g. Ctrl+Shift+P)", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		container.NewGridWithColumns(2,
			container.NewBorder(nil, nil, widget.NewLabel("Pause / Resume:"), nil, hkPauseEntry),
			container.NewBorder(nil, nil, widget.NewLabel("Skip Current:"), nil, hkSkipEntry),
			container.NewBorder(nil, nil, widget.NewLabel("Replay Last:"), nil, hkReplayEntry),
			container.NewBorder(nil, nil, widget.NewLabel("Panic Mute:"), nil, hkPanicEntry),
		),
	), hc)

	updatesCard := newCompactSurfaceCard(container.NewVBox(
		widget.NewLabelWithStyle("Current Version: "+AppVersion, fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		checkUpdatesOnStartupCk,
		container.NewHBox(checkUpdatesNowBtn),
		updateStatusLbl,
	), hc)

	tabs := container.NewAppTabs(
		container.NewTabItem("Voices", container.NewVScroll(insetPad(6, 14, 10, 6, container.NewVBox(
			voicesSelectionCard,
			voicePacksCard,
		)))),
		container.NewTabItem("Speech & Crowd", container.NewVScroll(insetPad(6, 14, 10, 6, container.NewVBox(
			coalescenceCard,
			crowdControlCard,
		)))),
		container.NewTabItem("Identity & Overrides", container.NewVScroll(insetPad(6, 14, 10, 6, container.NewVBox(
			identityCard,
			chatterOverridesCard,
		)))),
		container.NewTabItem("Translation & Hotkeys", container.NewVScroll(insetPad(6, 14, 10, 6, container.NewVBox(
			translationCard,
			hotkeysCard,
		)))),
		container.NewTabItem("Updates", container.NewVScroll(insetPad(6, 14, 10, 6, updatesCard))),
	)

	d := dialog.NewCustomConfirm("Hearsay Settings & Voices", "Save Changes", "Cancel", container.NewBorder(nil, widget.NewSeparator(), nil, nil, tabs), func(save bool) {
		if !save {
			return
		}
		var selectedModels []string
		for _, spec := range tts.AllModelFamilies {
			if c, ok := modelChecks[spec.ID]; ok && c.Checked {
				selectedModels = append(selectedModels, spec.ID)
			}
		}
		if len(selectedModels) == 0 {
			selectedModels = []string{tts.ModelSupertonic}
		}
		defVoiceID := labelToVoiceID[defaultVoiceSel.Selected]
		if defVoiceID == "" {
			defVoiceID = tts.VoiceIDFromLabel(defaultVoiceSel.Selected)
		}

		prevSnap := mw.Session.ConfigSnapshot()
		prevModels := slices.Clone(prevSnap.Audio.EffectiveEnabledModels())
		modelsChanged := !slices.Equal(prevModels, selectedModels)
		newAutoBlendCount := tcConfig.NormalizeAutoBlendCount(int(math.Round(autoBlendSlider.Value)))
		blendsChanged := prevSnap.Audio.AutoBlendCount != newAutoBlendCount ||
			prevSnap.Audio.HashChatterVoices != hashVoicesCk.Checked ||
			!slices.Equal(prevSnap.Audio.DisabledChatterVoices, disabledChatterVoices)
		needsReload := modelsChanged || mw.Session.Engine() == nil
		if !needsReload {
			for _, m := range selectedModels {
				if !tts.IsModelFamilyInstalled(modelDir, m, cfg.Audio.UseGPU) {
					needsReload = true
					break
				}
			}
		}

		flushMyUser()
		flushPriority()
		flushIgnored()
		flushBotPrefix()
		flushIgnorePhrase()

		_ = mw.Session.UpdateConfig(func(c *config.Config) {
			c.Identity.MyUsernames = formatScopedIdentities(myUsernames)
			c.Identity.PriorityChatters = formatScopedIdentities(priorityUsers)
			c.Identity.IgnoredChatters = formatScopedIdentities(ignoredUsers)
			c.Identity.ChatterVoices = maps.Clone(chatterVoiceMap)
			c.Identity.ChatterSpeeds = maps.Clone(chatterSpeedMap)

			c.Audio.OutputDeviceID = dlgDevMap[dlgDeviceSel.Selected]
			c.Audio.EnabledModels = selectedModels
			if defVoiceID != "" {
				c.Audio.DefaultVoice = defVoiceID
			}
			c.Audio.HashChatterVoices = hashVoicesCk.Checked
			c.Audio.SmartGenderVoices = smartGenderCk.Checked
			c.Audio.UnknownGenderPolicy = labelToUnknownGenderPolicy(unknownGenderSel.Selected)
			c.Audio.DisabledChatterVoices = slices.Clone(disabledChatterVoices)
			c.Audio.AutoBlendCount = newAutoBlendCount
			c.Audio.AvoidReservedChatterVoices = avoidReservedCk.Checked
			c.Audio.SpeakChannelOnSwitch = speakSwitchCk.Checked
			c.Audio.SpeakNames = speakNamesCk.Checked
			c.Audio.NaturalizeNames = naturalizeNamesCk.Checked
			c.Audio.CoalesceSeconds = labelToCoalesceSec(coalesceSel.Selected)
			c.Audio.SpeakEmotes = speakEmotesCk.Checked
			c.Audio.DeduplicateEmotes = dedupeEmotesCk.Checked
			c.Audio.StripEmotePrefixes = stripEmotePrefixesCk.Checked
			c.Audio.MaxDuplicateWords = labelToDupWords(dupWordsSel.Selected)
			c.Audio.StripZalgo = stripZalgoCk.Checked
			c.Audio.StripASCIIArt = stripASCIIArtCk.Checked
			c.Audio.EarconsEnabled = earconsCk.Checked

			c.Accessibility.ShowChannelIcons = showChannelIconsCk.Checked

			if cd, err := strconv.Atoi(strings.TrimSpace(cooldownEntry.Text)); err == nil && cd >= 0 {
				c.Crowd.ChatterCooldownSec = cd
			}
			if pg, err := strconv.Atoi(strings.TrimSpace(pacingEntry.Text)); err == nil && pg >= 0 {
				c.Crowd.GlobalPacingMs = pg
			}
			c.Crowd.IgnoreKnownBots = ignoreKnownBotsCk.Checked
			c.Crowd.IgnoreBotCommands = ignoreBotCmdsCk.Checked
			if len(botPrefixes) > 0 {
				c.Crowd.BotCommandPrefixes = slices.Clone(botPrefixes)
			} else {
				c.Crowd.BotCommandPrefixes = []string{"!"}
			}
			c.Crowd.SkipShortSpam = skipSpamCk.Checked
			c.Crowd.DeduplicateCopypasta = dedupeCopypastaCk.Checked
			c.Crowd.SpeakNoTextEvents = speakNoTextCk.Checked

			c.Translation.Enabled = transEnabledCk.Checked
			c.Translation.TargetLang = strings.TrimSpace(targetLangEntry.Text)
			c.Translation.IgnorePhrases = slices.Clone(ignorePhrases)

			c.Accessibility.Hotkeys.PauseResume = strings.TrimSpace(hkPauseEntry.Text)
			c.Accessibility.Hotkeys.SkipCurrent = strings.TrimSpace(hkSkipEntry.Text)
			c.Accessibility.Hotkeys.ReplayLast = strings.TrimSpace(hkReplayEntry.Text)
			c.Accessibility.Hotkeys.PanicMute = strings.TrimSpace(hkPanicEntry.Text)

			c.Update.CheckOnStartup = checkUpdatesOnStartupCk.Checked
		})
		updated := mw.Session.ConfigSnapshot()
		mw.refreshOutputDeviceSelect()
		if mw.speakEmotesCk != nil && mw.speakEmotesCk.Checked != updated.Audio.SpeakEmotes {
			mw.speakEmotesCk.SetChecked(updated.Audio.SpeakEmotes)
		}
		if mw.channelIconsCk != nil && mw.channelIconsCk.Checked != updated.Accessibility.ShowChannelIcons {
			mw.channelIconsCk.SetChecked(updated.Accessibility.ShowChannelIcons)
		}
		mw.registerHotkeys(updated.Accessibility.Hotkeys)
		mw.refreshLog()

		if needsReload {
			go func() {
				err := mw.Session.ReloadEngine(modelDir, func(modelName string, pct float64) {
					fyne.Do(func() {
						if mw.nowSpeakingLbl != nil {
							mw.nowSpeakingLbl.SetText(fmt.Sprintf("Downloading %s voice pack (%.0f%%)...", modelName, pct*100))
						}
					})
				})
				fyne.Do(func() {
					if err != nil {
						_ = mw.Session.UpdateConfig(func(c *config.Config) {
							c.Audio.EnabledModels = prevModels
						})
						if mw.nowSpeakingLbl != nil {
							mw.nowSpeakingLbl.SetText("Voice pack download failed: " + err.Error())
						}
						return
					}
					if mw.nowSpeakingLbl != nil {
						mw.nowSpeakingLbl.SetText(fmt.Sprintf("Loaded %d voice pack(s) ready!", len(selectedModels)))
					}
				})
			}()
		} else if blendsChanged {
			go func() {
				if mw.nowSpeakingLbl != nil {
					fyne.Do(func() {
						mw.nowSpeakingLbl.SetText("Updating pre-compiled blended voices...")
					})
				}
				err := mw.Session.SyncAutoBlends()
				fyne.Do(func() {
					if mw.nowSpeakingLbl == nil {
						return
					}
					switch {
					case err != nil:
						mw.nowSpeakingLbl.SetText("Blended voice update failed: " + err.Error())
					case newAutoBlendCount == 0 || !hashVoicesCk.Checked:
						mw.nowSpeakingLbl.SetText("Pre-compiled blended voices disabled.")
					default:
						mw.nowSpeakingLbl.SetText("Pre-compiled blended voice pool ready!")
					}
				})
			}()
		}
	}, mw.Window)
	if tabIndex >= 0 && tabIndex < len(tabs.Items) {
		tabs.SelectIndex(tabIndex)
	}
	d.Resize(fyne.NewSize(820, 760))
	d.Show()
	return tabs
}

func packShortSummary(spec tts.ModelFamilySpec) string {
	switch spec.ID {
	case tts.ModelKokoro:
		return "28 EN voices · Highest naturalness"
	case tts.ModelKokoroIntl:
		return "26 multilingual voices · Shares Kokoro"
	case tts.ModelSupertonic:
		return "10 voices · Ultra-fast CPU default"
	case tts.ModelKittenMini:
		return "8 lightweight voices · ~65 MB"
	case tts.ModelKittenNano:
		return "8 ultra-light voices · ~20 MB"
	case tts.ModelPiper:
		return "Multi-speaker VITS · Offline CPU"
	default:
		return spec.Summary
	}
}

type scopedIdentity struct {
	Platform string
	Name     string
}

type scopedListEditorConfig struct {
	platOptions  []string
	defaultPlat  string
	placeholder  string
	addLabel     string
	addTip       string
	emptyText    string
	cols         int
	showAllBadge bool
}

func buildScopedIdentityEditor(
	mw *MainWindow,
	items *[]scopedIdentity,
	cfg scopedListEditorConfig,
) (addBar fyne.CanvasObject, listBox *fyne.Container, flushPending func()) {
	platSel := widget.NewSelect(cfg.platOptions, nil)
	platSel.SetSelected(cfg.defaultPlat)

	entry := widget.NewEntry()
	entry.SetPlaceHolder(cfg.placeholder)

	if cfg.cols >= 2 {
		listBox = container.NewGridWithColumns(cfg.cols)
	} else {
		listBox = newTightVBox(3)
	}

	var rebuild func()
	rebuild = func() {
		listBox.RemoveAll()
		if len(*items) == 0 {
			listBox.Add(newSubtleLabel(cfg.emptyText))
		} else {
			for i, it := range *items {
				idx := i
				var icon fyne.Resource
				badge := ""
				if it.Platform != "" {
					icon = assets.PlatformIcon(it.Platform)
				} else if cfg.showAllBadge {
					badge = "ALL"
				}
				chip, _ := newRemovableChip(icon, badge, it.Name, func() {
					*items = slices.Delete(*items, idx, idx+1)
					rebuild()
				})
				listBox.Add(chip)
			}
		}
		listBox.Refresh()
	}

	flushPending = func() {
		raw := strings.TrimSpace(entry.Text)
		if raw == "" {
			return
		}
		parsed := parseScopedIdentity(raw)
		if parsed.Platform == "" {
			parsed.Platform = platformOptionToID(platSel.Selected)
		}
		*items = addUniqueScopedIdentity(*items, parsed)
		entry.SetText("")
		rebuild()
	}

	addBtn := mw.newTipBtn(cfg.addLabel, theme.ContentAddIcon(), cfg.addTip, flushPending)
	addBtn.Importance = widget.MediumImportance
	entry.OnSubmitted = func(_ string) { flushPending() }

	addBar = container.NewBorder(nil, nil, newMinWidth(114, platSel), addBtn, entry)
	rebuild()
	return addBar, listBox, flushPending
}

func platformOptionToID(opt string) string {
	switch strings.ToLower(strings.TrimSpace(opt)) {
	case "twitch":
		return "twitch"
	case "youtube":
		return "youtube"
	case "kick":
		return "kick"
	case "tiktok":
		return "tiktok"
	default:
		return ""
	}
}

func parseScopedIdentity(raw string) scopedIdentity {
	trimmed := strings.TrimSpace(raw)
	if before, after, ok := strings.Cut(trimmed, ":"); ok {
		plat := platformOptionToID(before)
		switch strings.ToLower(strings.TrimSpace(before)) {
		case "tw":
			plat = "twitch"
		case "yt":
			plat = "youtube"
		case "tt":
			plat = "tiktok"
		}
		name := strings.TrimLeft(strings.TrimSpace(after), "@")
		if plat != "" && name != "" {
			return scopedIdentity{Platform: plat, Name: name}
		}
	}
	return scopedIdentity{Name: strings.TrimLeft(trimmed, "@")}
}

func formatScopedIdentity(id scopedIdentity) string {
	name := strings.TrimLeft(strings.TrimSpace(id.Name), "@")
	if name == "" {
		return ""
	}
	plat := strings.ToLower(strings.TrimSpace(id.Platform))
	if plat == "" {
		return name
	}
	return plat + ":" + name
}

func parseScopedIdentities(list []string) []scopedIdentity {
	var out []scopedIdentity
	for _, raw := range list {
		out = addUniqueScopedIdentity(out, parseScopedIdentity(raw))
	}
	return out
}

func formatScopedIdentities(list []scopedIdentity) []string {
	out := make([]string, 0, len(list))
	for _, id := range list {
		if formatted := formatScopedIdentity(id); formatted != "" {
			out = append(out, formatted)
		}
	}
	return out
}

func addUniqueScopedIdentity(list []scopedIdentity, item scopedIdentity) []scopedIdentity {
	item.Name = strings.TrimLeft(strings.TrimSpace(item.Name), "@")
	item.Platform = strings.ToLower(strings.TrimSpace(item.Platform))
	if item.Name == "" {
		return list
	}
	for _, existing := range list {
		if existing.Platform == item.Platform && strings.EqualFold(existing.Name, item.Name) {
			return list
		}
	}
	return append(list, item)
}

func addUniqueListItem(list []string, raw string, caseInsensitive bool) []string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return list
	}
	for _, existing := range list {
		if caseInsensitive {
			if strings.EqualFold(strings.TrimSpace(existing), trimmed) {
				return list
			}
		} else if strings.TrimSpace(existing) == trimmed {
			return list
		}
	}
	return append(list, trimmed)
}

func formatPermittedVoicesSummary(enabledModels []string, disabledVoices []string) string {
	all := tts.VoiceIDsForModels(enabledModels)
	if len(all) == 0 {
		all = tts.VoiceIDsForModels([]string{tts.ModelSupertonic})
	}
	permitted := chat.FilterPermittedVoices(all, disabledVoices)
	fem, masc, _ := chat.SplitVoicePoolByGender(permitted)
	if len(permitted) == len(all) {
		return fmt.Sprintf("All %d voices permitted (%dF / %dM)", len(all), len(fem), len(masc))
	}
	return fmt.Sprintf("%d of %d voices permitted (%dF / %dM)", len(permitted), len(all), len(fem), len(masc))
}

func showPermittedVoicesDialog(
	w fyne.Window,
	enabledModels []string,
	initialDisabled []string,
	onPreview func(voiceID string),
	onSave func(disabledVoices []string),
) {
	if len(enabledModels) == 0 {
		enabledModels = []string{tts.ModelSupertonic}
	}
	enabledSet := make(map[string]bool, len(enabledModels))
	for _, m := range enabledModels {
		clean := strings.ToLower(strings.TrimSpace(m))
		if clean != "" {
			enabledSet[clean] = true
		}
	}

	disabledSet := make(map[string]bool, len(initialDisabled))
	for _, d := range initialDisabled {
		if k := chat.CanonicalVoicePoolKey(d); k != "" {
			disabledSet[k] = true
		}
	}

	type checkItem struct {
		voiceID    string
		gender     string
		searchText string
		check      *widget.Check
		row        fyne.CanvasObject
	}
	type packGroup struct {
		hdr   fyne.CanvasObject
		sep   fyne.CanvasObject
		items []*checkItem
	}
	var items []*checkItem
	var groups []*packGroup
	var syncingChecks bool

	summaryLbl := widget.NewLabelWithStyle("", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	updateSummary := func() {
		var curDisabled []string
		allIDs := make([]string, 0, len(items))
		for _, it := range items {
			allIDs = append(allIDs, it.voiceID)
			if !it.check.Checked {
				curDisabled = append(curDisabled, it.voiceID)
			}
		}
		permitted := chat.FilterPermittedVoices(allIDs, curDisabled)
		fem, masc, _ := chat.SplitVoicePoolByGender(permitted)
		summaryLbl.SetText(fmt.Sprintf("Permitted: %d of %d voices (%d Feminine, %d Masculine)", len(permitted), len(allIDs), len(fem), len(masc)))
	}

	listBox := container.NewVBox()
	for _, spec := range tts.AllModelFamilies {
		if !enabledSet[spec.ID] {
			continue
		}
		hdr := widget.NewLabelWithStyle(spec.ShortName, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
		listBox.Add(hdr)
		grp := &packGroup{hdr: hdr}

		for _, vo := range spec.Voices {
			vid := vo.ID
			key := chat.CanonicalVoicePoolKey(vid)
			genderTag := "Neutral"
			pillBg := color.NRGBA{R: 0x33, G: 0x41, B: 0x55, A: 0xFF}
			pillFg := color.NRGBA{R: 0xCB, G: 0xD5, B: 0xE1, A: 0xFF}
			switch chat.ClassifyVoiceGender(vid) {
			case chat.GenderFeminine:
				genderTag = "Feminine"
				pillBg = color.NRGBA{R: 0x3B, G: 0x28, B: 0x66, A: 0xFF}
				pillFg = color.NRGBA{R: 0xE9, G: 0xD5, B: 0xFF, A: 0xFF}
			case chat.GenderMasculine:
				genderTag = "Masculine"
				pillBg = color.NRGBA{R: 0x1E, G: 0x3A, B: 0x5F, A: 0xFF}
				pillFg = color.NRGBA{R: 0xBF, G: 0xDB, B: 0xFE, A: 0xFF}
			}

			ck := widget.NewCheck(vo.Label, func(_ bool) {
				if syncingChecks {
					return
				}
				updateSummary()
			})
			ck.SetChecked(!disabledSet[key])

			genderPill := newPillBadge(genderTag, pillBg, pillFg)
			prevBtn := widget.NewButtonWithIcon("Preview", theme.MediaPlayIcon(), func() {
				if onPreview != nil {
					onPreview(vid)
				}
			})
			prevBtn.Importance = widget.LowImportance
			rightControls := container.NewHBox(container.NewCenter(genderPill), prevBtn)
			row := container.NewBorder(nil, nil, nil, rightControls, ck)
			listBox.Add(row)

			it := &checkItem{
				voiceID:    vid,
				gender:     genderTag,
				searchText: strings.ToLower(vo.Label + " " + vid + " " + spec.ShortName),
				check:      ck,
				row:        row,
			}
			items = append(items, it)
			grp.items = append(grp.items, it)
		}
		sep := widget.NewSeparator()
		listBox.Add(sep)
		grp.sep = sep
		groups = append(groups, grp)
	}

	updateSummary()

	searchEntry := widget.NewEntry()
	searchEntry.SetPlaceHolder("Filter voices by name or language...")
	genderSel := widget.NewSelect([]string{"All Genders", "Feminine", "Masculine", "Neutral"}, nil)
	genderSel.SetSelected("All Genders")

	applyFilters := func() {
		q := strings.ToLower(strings.TrimSpace(searchEntry.Text))
		g := genderSel.Selected
		for _, grp := range groups {
			anyVisible := false
			for _, it := range grp.items {
				matchQ := q == "" || strings.Contains(it.searchText, q)
				matchG := g == "All Genders" || it.gender == g
				if matchQ && matchG {
					it.row.Show()
					anyVisible = true
				} else {
					it.row.Hide()
				}
			}
			if anyVisible {
				grp.hdr.Show()
				grp.sep.Show()
			} else {
				grp.hdr.Hide()
				grp.sep.Hide()
			}
		}
		listBox.Refresh()
	}
	searchEntry.OnChanged = func(_ string) { applyFilters() }
	genderSel.OnChanged = func(_ string) { applyFilters() }

	selectAllBtn := widget.NewButton("Select All", func() {
		syncingChecks = true
		for _, it := range items {
			if it.row.Visible() {
				it.check.SetChecked(true)
			}
		}
		syncingChecks = false
		updateSummary()
	})
	deselectAllBtn := widget.NewButton("Deselect All", func() {
		syncingChecks = true
		for _, it := range items {
			if it.row.Visible() {
				it.check.SetChecked(false)
			}
		}
		syncingChecks = false
		updateSummary()
	})

	topBar := container.NewBorder(
		nil,
		nil,
		nil,
		container.NewHBox(selectAllBtn, newHSpacer(4), deselectAllBtn),
		summaryLbl,
	)
	filterBar := container.NewBorder(nil, nil, nil, genderSel, searchEntry)

	scroll := container.NewVScroll(insetPad(2, 14, 6, 2, listBox))
	scroll.SetMinSize(fyne.NewSize(580, 328))

	desc := newSubtleLabel("Uncheck any voices you do not want automatically assigned to random chatters:")

	content := container.NewBorder(
		container.NewVBox(desc, topBar, filterBar, widget.NewSeparator()),
		widget.NewSeparator(),
		nil,
		nil,
		scroll,
	)

	dlg := dialog.NewCustomConfirm("Permitted Chatter Voices", "Save", "Cancel", content, func(confirmed bool) {
		if !confirmed {
			return
		}
		var disabled []string
		for _, it := range items {
			if !it.check.Checked {
				disabled = append(disabled, it.voiceID)
			}
		}
		if onSave != nil {
			onSave(disabled)
		}
	}, w)
	dlg.Resize(fyne.NewSize(660, 530))
	dlg.Show()
}

func showAutoBlendsDialog(
	w fyne.Window,
	enabledModels []string,
	disabledVoices []string,
	count int,
	onPreview func(voiceID string),
) {
	if w == nil {
		return
	}
	blends := tts.GenerateAutoBlends(enabledModels, disabledVoices, count)
	actualCount, ramMB, diskMB := tts.EstimateAutoBlendFootprint(enabledModels, disabledVoices, count)

	type blendItem struct {
		gender     string
		searchText string
		row        fyne.CanvasObject
	}
	type packGroup struct {
		hdr   fyne.CanvasObject
		sep   fyne.CanvasObject
		items []*blendItem
	}

	var femCount, mascCount, neutCount int
	var kokoroBlends, supertonicBlends []int
	for idx, b := range blends {
		switch strings.ToLower(strings.TrimSpace(b.Gender)) {
		case "m":
			mascCount++
		case "n":
			neutCount++
		default:
			femCount++
		}
		switch tts.CanonicalBlendFamily(b.Family) {
		case tts.ModelSupertonic:
			supertonicBlends = append(supertonicBlends, idx)
		default:
			kokoroBlends = append(kokoroBlends, idx)
		}
	}

	summaryText := "No pre-compiled blended voices active."
	if actualCount > 0 {
		if neutCount > 0 {
			summaryText = fmt.Sprintf(
				"%d Pre-Compiled Blended Voices (%d Feminine, %d Masculine, %d Neutral) · ~%.1f MB RAM, ~%.1f MB disk",
				actualCount, femCount, mascCount, neutCount, ramMB, diskMB,
			)
		} else {
			summaryText = fmt.Sprintf(
				"%d Pre-Compiled Blended Voices (%d Feminine, %d Masculine) · ~%.1f MB RAM, ~%.1f MB disk",
				actualCount, femCount, mascCount, ramMB, diskMB,
			)
		}
	}
	summaryLbl := widget.NewLabelWithStyle(summaryText, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})

	listBox := container.NewVBox()
	var groups []*packGroup
	hasUncompiled := false

	addGroup := func(shortName string, indices []int) {
		if len(indices) == 0 {
			return
		}
		hdr := widget.NewLabelWithStyle(shortName, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
		listBox.Add(hdr)
		grp := &packGroup{hdr: hdr}

		for _, idx := range indices {
			b := blends[idx]
			vid := b.ID
			genderTag := "Feminine"
			pillBg := color.NRGBA{R: 0x3B, G: 0x28, B: 0x66, A: 0xFF}
			pillFg := color.NRGBA{R: 0xE9, G: 0xD5, B: 0xFF, A: 0xFF}
			switch {
			case strings.EqualFold(b.Gender, "m") || chat.ClassifyVoiceGender(vid) == chat.GenderMasculine:
				genderTag = "Masculine"
				pillBg = color.NRGBA{R: 0x1E, G: 0x3A, B: 0x5F, A: 0xFF}
				pillFg = color.NRGBA{R: 0xBF, G: 0xDB, B: 0xFE, A: 0xFF}
			case strings.EqualFold(b.Gender, "n") || chat.ClassifyVoiceGender(vid) == chat.GenderNeutral:
				genderTag = "Neutral"
				pillBg = color.NRGBA{R: 0x33, G: 0x41, B: 0x55, A: 0xFF}
				pillFg = color.NRGBA{R: 0xCB, G: 0xD5, B: 0xE1, A: 0xFF}
			}

			weightBPct := int(math.Round(float64(b.WeightB) * 100))
			weightAPct := 100 - weightBPct
			title := strings.TrimPrefix(b.Name, "Auto Blend — ")
			rowLbl := widget.NewLabel(fmt.Sprintf("%s  (%d%% / %d%%)  [%s]", title, weightAPct, weightBPct, vid))
			rowLbl.Truncation = fyne.TextTruncateEllipsis

			genderPill := newPillBadge(genderTag, pillBg, pillFg)
			prevBtn := widget.NewButtonWithIcon("Preview", theme.MediaPlayIcon(), func() {
				if onPreview != nil {
					onPreview(vid)
				}
			})
			prevBtn.Importance = widget.LowImportance
			if _, compiled := tts.AutoVoiceBlendByID(vid); !compiled {
				prevBtn.Disable()
				hasUncompiled = true
			}

			rightControls := container.NewHBox(container.NewCenter(genderPill), prevBtn)
			row := container.NewBorder(nil, nil, nil, rightControls, rowLbl)
			listBox.Add(row)

			grp.items = append(grp.items, &blendItem{
				gender:     genderTag,
				searchText: strings.ToLower(fmt.Sprintf("%s %s %s %s %s", title, b.VoiceA, b.VoiceB, vid, shortName)),
				row:        row,
			})
		}

		sep := widget.NewSeparator()
		listBox.Add(sep)
		grp.sep = sep
		groups = append(groups, grp)
	}

	addGroup("Kokoro-82M", kokoroBlends)
	addGroup("Supertonic INT8", supertonicBlends)

	if actualCount == 0 {
		listBox.Add(newSubtleLabel("Move the Blended Pool slider above 0 to generate pre-compiled blended voices."))
	}

	searchEntry := widget.NewEntry()
	searchEntry.SetPlaceHolder("Filter blends by voice name, model, or ID...")
	genderSel := widget.NewSelect([]string{"All Genders", "Feminine", "Masculine", "Neutral"}, nil)
	genderSel.SetSelected("All Genders")

	applyFilters := func() {
		q := strings.ToLower(strings.TrimSpace(searchEntry.Text))
		g := genderSel.Selected
		for _, grp := range groups {
			anyVisible := false
			for _, it := range grp.items {
				matchQ := q == "" || strings.Contains(it.searchText, q)
				matchG := g == "All Genders" || it.gender == g
				if matchQ && matchG {
					it.row.Show()
					anyVisible = true
				} else {
					it.row.Hide()
				}
			}
			if anyVisible {
				grp.hdr.Show()
				grp.sep.Show()
			} else {
				grp.hdr.Hide()
				grp.sep.Hide()
			}
		}
		listBox.Refresh()
	}
	searchEntry.OnChanged = func(_ string) { applyFilters() }
	genderSel.OnChanged = func(_ string) { applyFilters() }

	filterBar := container.NewBorder(nil, nil, nil, genderSel, searchEntry)
	scroll := container.NewVScroll(insetPad(2, 14, 6, 2, listBox))
	scroll.SetMinSize(fyne.NewSize(580, 328))

	descText := "These deterministic same-gender blends expand the automatic chatter voice pool without cluttering manual voice pickers."
	if hasUncompiled {
		descText = "Save Changes to compile newly adjusted blends for audio preview."
	}
	desc := newSubtleLabel(descText)

	content := container.NewBorder(
		container.NewVBox(desc, summaryLbl, filterBar, widget.NewSeparator()),
		widget.NewSeparator(),
		nil,
		nil,
		scroll,
	)

	dlg := dialog.NewCustom("Pre-Compiled Blended Voices", "Close", content, w)
	dlg.Resize(fyne.NewSize(680, 540))
	dlg.Show()
}
