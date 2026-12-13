//go:build docshots

package ui

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	fynetest "fyne.io/fyne/v2/test"
	"github.com/mrpoundsign/appinstaller/pkg/updater"

	"github.com/mrpoundsign/Hearsay/internal/config"
	"github.com/mrpoundsign/Hearsay/internal/listener"
	"github.com/mrpoundsign/TownCrier/pkg/audio"
	"github.com/mrpoundsign/TownCrier/pkg/chat"
	"github.com/mrpoundsign/TownCrier/pkg/tts"
)

func TestGenerateDocShots(t *testing.T) {
	outDir := os.Getenv("DOCSHOTS_OUT_DIR")
	if outDir == "" {
		outDir = filepath.Join("..", "..", "docs", "screenshots")
	}

	tmpDir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", filepath.Join(tmpDir, "cache"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmpDir, "config"))
	t.Setenv("LOCALAPPDATA", filepath.Join(tmpDir, "localappdata"))
	t.Setenv("APPDATA", filepath.Join(tmpDir, "appdata"))
	t.Setenv("FYNE_DISABLE_DPI_DETECTION", "")
	t.Setenv("FYNE_SCALE", "")

	kokoroDir := filepath.Join(tmpDir, "models", "kokoro-en")
	seedDocShotModels(t, kokoroDir)

	prevResolveModelDir := resolveModelDir
	prevFormatModelDirDisplay := formatModelDirDisplay
	resolveModelDir = func() string { return kokoroDir }
	formatModelDirDisplay = func(string) string { return "Local AppData / TownCrier / models" }
	t.Cleanup(func() {
		resolveModelDir = prevResolveModelDir
		formatModelDirDisplay = prevFormatModelDirDisplay
	})

	store := config.NewMemoryStore()
	cfg := seedDocShotConfig()
	if err := store.Save(cfg); err != nil {
		t.Fatalf("save memory config: %v", err)
	}

	sess := listener.NewSession(cfg, store)
	sess.SetConnectorFactory(func(_ string, _ func(ev *chat.Event), onStatus func(status string, detail string)) (listener.SlotConnector, error) {
		return &noopConnector{onStatus: onStatus}, nil
	})

	mockEnum := func() ([]audio.DeviceInfo, error) {
		return []audio.DeviceInfo{
			{ID: "dev-headphones", Name: "Studio Headphones (Stereo)", IsDefault: true},
			{ID: "dev-speakers", Name: "Desktop Speakers (Line Out)", IsDefault: false},
			{ID: "dev-dac", Name: "USB DAC (Headset Earphone)", IsDefault: false},
		}, nil
	}

	appObj := fynetest.NewApp()
	appObj.Settings().SetTheme(NewHearsayTheme(1.0, false))
	t.Cleanup(func() {
		appObj.Quit()
	})

	mw := NewMainWindow(appObj, sess, mockEnum)
	t.Cleanup(func() {
		mw.Window.Close()
		_ = sess.Close()
	})

	mw.Window.Resize(fyne.NewSize(1280, 800))
	mw.Window.Show()

	addDocShotSlots(t, sess)
	seedDocShotChatEvents(sess)

	// Allow speechWorker to transition queued items to spoken, then refresh UI at final size.
	time.Sleep(150 * time.Millisecond)

	speakingEntry := listener.LogEntry{
		Platform: "twitch",
		Channel:  "MoCoMade",
		UserName: "StarlightKai",
		Text:     "@ViewerAlex Welcome in! Stereo pan sounds super clean tonight.",
		Pan:      -0.75,
		Status:   listener.StatusSpeaking,
	}

	mw.refreshMixerAndLibrary()
	mw.refreshLog()
	mw.updateNowSpeaking(&speakingEntry)

	// 1. Main Deck (1280x800)
	mw.libraryTabs.SelectIndex(0)
	captureWindowPNG(t, mw.Window, filepath.Join(outDir, "main-deck.png"))

	// 2. Saved Streamer Dialog (1280x800)
	mw.libraryTabs.SelectIndex(1)
	savedCopy := cfg.SavedStreamers[0]
	mw.showSavedStreamerDialog(&savedCopy)
	captureWindowPNG(t, mw.Window, filepath.Join(outDir, "saved-streamer-dialog.png"))
	clearOverlays(mw.Window)

	// 3. Settings: Voices & Voice Packs (1280x800)
	mw.showSettingsDialogOnTab(0)
	captureWindowPNG(t, mw.Window, filepath.Join(outDir, "settings-voices.png"))
	clearOverlays(mw.Window)

	// 4. Permitted Chatter Voices Dialog (1280x800)
	showPermittedVoicesDialog(
		mw.Window,
		[]string{tts.ModelSupertonic, tts.ModelKokoro},
		[]string{"supertonic:m5"},
		nil,
		nil,
	)
	captureWindowPNG(t, mw.Window, filepath.Join(outDir, "permitted-voices.png"))
	clearOverlays(mw.Window)

	// 5. Settings: Coalescence & Crowd Control (1280x800)
	_ = sess.UpdateConfig(func(c *config.Config) {
		c.Crowd.GlobalPacingMs = 250
	})
	mw.showSettingsDialogOnTab(1)
	captureWindowPNG(t, mw.Window, filepath.Join(outDir, "settings-crowd-control.png"))
	clearOverlays(mw.Window)

	// 6. Settings: Identity & Friends (1280x800)
	mw.showSettingsDialogOnTab(2)
	captureWindowPNG(t, mw.Window, filepath.Join(outDir, "settings-identity.png"))
	clearOverlays(mw.Window)

	// 7. In-App Update Available Dialog (1280x800)
	mw.updateBtn.SetText("Update v0.1.1")
	mw.updateBtn.Show()
	sampleRelease := &updater.ReleaseInfo{
		TagName:     "v0.1.1",
		Version:     "0.1.1",
		Name:        "Hearsay v0.1.1",
		PublishedAt: time.Date(2026, 11, 20, 18, 0, 0, 0, time.UTC),
		Body: "### What's New in Hearsay v0.1.1\n\n" +
			"- **Multi-Stream Stereo Mixer:** Finer `L`/`C`/`R` panning presets and faster channel switching.\n" +
			"- **Smart Gender Voice Matching:** Expanded offline first-name lexicon and curated voice pool filters.\n" +
			"- **Accessibility:** Improved High-Contrast focus rings and compact Channel Avatar badges.",
		Assets: []updater.Asset{
			{
				Name:               "Hearsay-v0.1.1-windows-amd64-setup.exe",
				BrowserDownloadURL: "https://example.invalid/Hearsay-v0.1.1-windows-amd64-setup.exe",
				Size:               48 * 1024 * 1024,
			},
		},
	}
	ShowHearsayUpdateDialog(mw.Window, sess, sampleRelease)
	captureWindowPNG(t, mw.Window, filepath.Join(outDir, "update-dialog.png"))
	clearOverlays(mw.Window)
	mw.updateBtn.Hide()

	// 8. High-Contrast Mode + 125% Text Scale + Channel Icons (1280x800)
	mw.channelIconsCk.SetChecked(true)
	mw.fontScaleSel.SetSelected("125%")
	mw.highContrastCk.SetChecked(true)
	mw.libraryTabs.SelectIndex(1)
	mw.refreshMixerAndLibrary()
	mw.refreshLog()
	mw.updateNowSpeaking(&speakingEntry)
	captureWindowPNG(t, mw.Window, filepath.Join(outDir, "high-contrast.png"))

	// Restore standard theme & text scale while keeping compact Channel Icons for Mini Player
	mw.highContrastCk.SetChecked(false)
	mw.fontScaleSel.SetSelected("100%")

	// 9. Compact Mini Player (500x415)
	mw.ToggleMiniMode()
	mw.Window.Resize(fyne.NewSize(500, 415))
	mw.refreshLog()
	mw.updateNowSpeaking(&speakingEntry)
	captureWindowPNG(t, mw.Window, filepath.Join(outDir, "mini-player.png"))

	// Optional multi-scale long-chat stress shots (150% and 175%) when DOCSHOTS_STRESS_DIR is provided.
	if stressDir := os.Getenv("DOCSHOTS_STRESS_DIR"); stressDir != "" {
		mw.ToggleMiniMode()
		mw.Window.Resize(fyne.NewSize(1280, 800))
		mw.fontScaleSel.SetSelected("150%")
		mw.refreshMixerAndLibrary()
		mw.refreshLog()
		mw.updateNowSpeaking(&speakingEntry)
		captureWindowPNG(t, mw.Window, filepath.Join(stressDir, "150%-long-chat.png"))

		mw.fontScaleSel.SetSelected("175%")
		mw.refreshMixerAndLibrary()
		mw.refreshLog()
		mw.updateNowSpeaking(&speakingEntry)
		captureWindowPNG(t, mw.Window, filepath.Join(stressDir, "175%-long-chat.png"))
	}
}

func seedDocShotModels(t *testing.T, kokoroDir string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Join(kokoroDir, "espeak-ng-data"), 0o755); err != nil {
		t.Fatalf("mkdir kokoro espeak-ng-data: %v", err)
	}
	for _, f := range []string{"model.onnx", "model.int8.onnx", "voices.bin", "tokens.txt", "lexicon-us-en.txt"} {
		if err := os.WriteFile(filepath.Join(kokoroDir, f), []byte("stub"), 0o600); err != nil {
			t.Fatalf("write %s: %v", f, err)
		}
	}

	supertonicDir := tts.ModelFamilyDir(kokoroDir, tts.ModelSupertonic)
	if err := os.MkdirAll(supertonicDir, 0o755); err != nil {
		t.Fatalf("mkdir supertonic: %v", err)
	}
	for _, f := range []string{
		"duration_predictor.int8.onnx",
		"text_encoder.int8.onnx",
		"vector_estimator.int8.onnx",
		"vocoder.int8.onnx",
		"tts.json",
		"unicode_indexer.bin",
		"voice.bin",
	} {
		if err := os.WriteFile(filepath.Join(supertonicDir, f), []byte("stub"), 0o600); err != nil {
			t.Fatalf("write %s: %v", f, err)
		}
	}
}

func seedDocShotConfig() *config.Config {
	cfg := config.DefaultConfig()
	cfg.Audio.OutputDeviceID = "dev-headphones"
	cfg.Audio.MasterVolume = 1.0
	cfg.Audio.DefaultSpeed = 1.1
	cfg.Audio.DefaultVoice = "supertonic:f1"
	cfg.Audio.EnabledModels = []string{tts.ModelSupertonic, tts.ModelKokoro}
	cfg.Audio.HashChatterVoices = true
	cfg.Audio.SmartGenderVoices = true
	cfg.Audio.UnknownGenderPolicy = "balanced"
	cfg.Audio.DisabledChatterVoices = []string{"supertonic:m5"}
	cfg.Audio.SpeakChannelOnSwitch = true
	cfg.Audio.SpeakNames = true
	cfg.Audio.NaturalizeNames = true
	cfg.Audio.CoalesceSeconds = 30
	cfg.Audio.SpeakEmotes = false
	cfg.Audio.DeduplicateEmotes = true
	cfg.Audio.StripEmotePrefixes = true
	cfg.Audio.MaxDuplicateWords = 2
	cfg.Audio.StripZalgo = true
	cfg.Audio.StripASCIIArt = true
	cfg.Audio.EarconsEnabled = true

	cfg.Identity.MyUsernames = []string{"twitch:vieweralex", "youtube:ViewerAlex"}
	cfg.Identity.PriorityChatters = []string{"StarlightKai", "ModNova"}
	cfg.Identity.IgnoredChatters = []string{"SpamBot9000"}
	cfg.Identity.ChatterVoices = map[string]string{
		"mocomade":     "supertonic:m2",
		"starlightkai": "af_bella",
	}
	cfg.Identity.ChatterSpeeds = map[string]float64{
		"mocomade":     1.15,
		"starlightkai": 1.05,
	}

	cfg.Crowd.DefaultFilterMode = config.FilterAll
	cfg.Crowd.ChatterCooldownSec = 5
	cfg.Crowd.GlobalPacingMs = 0
	cfg.Crowd.IgnoreKnownBots = true
	cfg.Crowd.IgnoreBotCommands = true
	cfg.Crowd.BotCommandPrefixes = []string{"!", "?"}
	cfg.Crowd.SkipShortSpam = true
	cfg.Crowd.DeduplicateCopypasta = true

	cfg.Accessibility.UIScale = "1.0"
	cfg.Accessibility.FontScale = 1.0
	cfg.Accessibility.HighContrast = false
	cfg.Accessibility.ShowChannelIcons = false

	cfg.SavedStreamers = []config.SavedStreamer{
		{
			ID:          "mocomade",
			DisplayName: "MoCoMade",
			Channels: []config.StreamSlotConfig{
				{Platform: "twitch", Channel: "mocomade", DisplayName: "MoCoMade", Volume: 1.0, Pan: -0.75},
				{Platform: "youtube", Channel: "MoCoMade", DisplayName: "MoCoMade", Volume: 1.0, Pan: -0.75},
			},
		},
		{
			ID:          "techcraftlive",
			DisplayName: "TechCraftLive",
			Channels: []config.StreamSlotConfig{
				{Platform: "youtube", Channel: "TechCraftLive", DisplayName: "TechCraftLive", Volume: 0.95, Pan: 0.75},
			},
		},
		{
			ID:          "nightowldj",
			DisplayName: "NightOwlDJ",
			Channels: []config.StreamSlotConfig{
				{Platform: "kick", Channel: "nightowldj", DisplayName: "NightOwlDJ", Volume: 0.80, Pan: 0.0},
				{Platform: "tiktok", Channel: "nightowldj", DisplayName: "NightOwlDJ", Volume: 0.80, Pan: 0.0},
			},
		},
	}

	cfg.Lineups = []config.Lineup{
		{
			ID:   "friday-costream",
			Name: "Friday Co-Stream (L/R Stereo)",
			Slots: []config.StreamSlotConfig{
				{Platform: "twitch", Channel: "mocomade", DisplayName: "MoCoMade", Volume: 1.0, Pan: -0.75},
				{Platform: "youtube", Channel: "TechCraftLive", DisplayName: "TechCraftLive", Volume: 0.95, Pan: 0.75},
			},
		},
		{
			ID:   "late-night-trio",
			Name: "Late-Night Radio Trio",
			Slots: []config.StreamSlotConfig{
				{Platform: "twitch", Channel: "mocomade", DisplayName: "MoCoMade", Volume: 1.0, Pan: -0.65},
				{Platform: "youtube", Channel: "TechCraftLive", DisplayName: "TechCraftLive", Volume: 0.95, Pan: 0.65},
				{Platform: "kick", Channel: "nightowldj", DisplayName: "NightOwlDJ", Volume: 0.80, Pan: 0.0},
			},
		},
	}
	return cfg
}

func addDocShotSlots(t *testing.T, sess *listener.Session) {
	t.Helper()
	slots := []config.StreamSlotConfig{
		{
			Platform:    "twitch",
			Channel:     "mocomade",
			DisplayName: "MoCoMade",
			Volume:      1.0,
			Pan:         -0.75,
			CrowdFilter: config.FilterAll,
		},
		{
			Platform:    "youtube",
			Channel:     "TechCraftLive",
			DisplayName: "TechCraftLive",
			Volume:      0.95,
			Pan:         0.75,
			CrowdFilter: config.FilterSubsVIPsMods,
		},
		{
			Platform:    "kick",
			Channel:     "nightowldj",
			DisplayName: "NightOwlDJ",
			Volume:      0.80,
			Pan:         0.0,
			CrowdFilter: "",
		},
	}
	for _, sl := range slots {
		if err := sess.AddSlot(sl); err != nil {
			t.Fatalf("AddSlot(%s): %v", sl.SlotID(), err)
		}
	}
}

func seedDocShotChatEvents(sess *listener.Session) {
	events := []struct {
		slotID string
		ev     chat.Event
	}{
		{
			slotID: "twitch:mocomade",
			ev: chat.Event{
				Kind:        chat.EventKindMessage,
				Platform:    "twitch",
				Channel:     "mocomade",
				UserName:    "PixelRacer",
				DisplayName: "PixelRacer",
				Roles:       []string{"subscriber"},
				Text:        "Audio levels are super crisp on the co-stream tonight!",
				Raw:         map[string]any{"sender": map[string]any{"identity": map[string]any{"color": "#38BDF8"}}},
			},
		},
		{
			slotID: "youtube:techcraftlive",
			ev: chat.Event{
				Kind:        chat.EventKindMessage,
				Platform:    "youtube",
				Channel:     "TechCraftLive",
				UserName:    "CircuitMage",
				DisplayName: "CircuitMage",
				Roles:       []string{"subscriber"},
				Text:        "Wait until you see the live soldering rig camera angle, the macro lens picks up every trace on the PCB.",
				Raw:         map[string]any{"sender": map[string]any{"identity": map[string]any{"color": "#F472B6"}}},
			},
		},
		{
			slotID: "twitch:mocomade",
			ev: chat.Event{
				Kind:        chat.EventKindMessage,
				Platform:    "twitch",
				Channel:     "mocomade",
				UserName:    "HypeBotSpammer",
				DisplayName: "HypeBotSpammer",
				Text:        "KEKW",
				Raw:         map[string]any{"sender": map[string]any{"identity": map[string]any{"color": "#FB923C"}}},
			},
		},
		{
			slotID: "kick:nightowldj",
			ev: chat.Event{
				Kind:        chat.EventKindMessage,
				Platform:    "kick",
				Channel:     "nightowldj",
				UserName:    "BassLine_88",
				DisplayName: "BassLine_88",
				Text:        "That synth transition into the lo-fi break was seamless!",
				Raw:         map[string]any{"sender": map[string]any{"identity": map[string]any{"color": "#4ADE80"}}},
			},
		},
		{
			slotID: "twitch:mocomade",
			ev: chat.Event{
				Kind:        chat.EventKindMessage,
				Platform:    "twitch",
				Channel:     "mocomade",
				UserName:    "ViewerAlex",
				DisplayName: "ViewerAlex",
				Text:        "Testing stereo panning left/right between both streams right now.",
				Raw:         map[string]any{"sender": map[string]any{"identity": map[string]any{"color": "#A78BFA"}}},
			},
		},
		{
			slotID: "youtube:techcraftlive",
			ev: chat.Event{
				Kind:        chat.EventKindMessage,
				Platform:    "youtube",
				Channel:     "TechCraftLive",
				UserName:    "ModNova",
				DisplayName: "ModNova",
				Roles:       []string{"moderator"},
				Text:        "Reminder: tournament bracket predictions close in 5 minutes! Check the pinned rules if you are switching between Left and Right co-stream chats tonight.",
				Raw:         map[string]any{"sender": map[string]any{"identity": map[string]any{"color": "#FBBF24"}}},
			},
		},
		{
			slotID: "kick:nightowldj",
			ev: chat.Event{
				Kind:        chat.EventKindMessage,
				Platform:    "kick",
				Channel:     "nightowldj",
				UserName:    "VinylScout",
				DisplayName: "VinylScout",
				Text:        "Loving the late-night ambient set, keep the BPM steady.",
				Raw:         map[string]any{"sender": map[string]any{"identity": map[string]any{"color": "#2DD4BF"}}},
			},
		},
		{
			slotID: "twitch:mocomade",
			ev: chat.Event{
				Kind:        chat.EventKindMessage,
				Platform:    "twitch",
				Channel:     "mocomade",
				UserName:    "StarlightKai",
				DisplayName: "StarlightKai",
				Roles:       []string{"vip"},
				Text:        "@ViewerAlex Welcome in! Stereo pan sounds super clean tonight.",
				Raw:         map[string]any{"sender": map[string]any{"identity": map[string]any{"color": "#34D399"}}},
			},
		},
	}

	for _, item := range events {
		ev := item.ev
		sess.HandleInboundEvent(item.slotID, &ev)
	}
}

func flushUIAndRefresh(w fyne.Window) {
	time.Sleep(80 * time.Millisecond)
	if w != nil && w.Canvas() != nil {
		if c := w.Canvas().Content(); c != nil {
			c.Refresh()
		}
		for _, ov := range w.Canvas().Overlays().List() {
			ov.Refresh()
		}
	}
	time.Sleep(40 * time.Millisecond)
}

func clearOverlays(w fyne.Window) {
	if w == nil || w.Canvas() == nil {
		return
	}
	for _, ov := range w.Canvas().Overlays().List() {
		ov.Hide()
		w.Canvas().Overlays().Remove(ov)
	}
}

func captureWindowPNG(t *testing.T, w fyne.Window, outPath string) {
	t.Helper()
	flushUIAndRefresh(w)
	img := w.Canvas().Capture()
	if img == nil {
		t.Fatalf("Canvas().Capture() returned nil for %s", outPath)
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(outPath), err)
	}
	f, err := os.Create(outPath)
	if err != nil {
		t.Fatalf("create %s: %v", outPath, err)
	}
	defer func() {
		if closeErr := f.Close(); closeErr != nil {
			t.Errorf("close %s: %v", outPath, closeErr)
		}
	}()
	if err := png.Encode(f, img); err != nil {
		t.Fatalf("encode png %s: %v", outPath, err)
	}
}
