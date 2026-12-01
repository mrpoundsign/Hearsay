package ui

import (
	"slices"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	fynetest "fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"

	"github.com/mrpoundsign/Hearsay/internal/config"
	"github.com/mrpoundsign/Hearsay/internal/listener"
	"github.com/mrpoundsign/TownCrier/pkg/audio"
	"github.com/mrpoundsign/TownCrier/pkg/chat"
)

type noopConnector struct {
	onStatus func(status string, detail string)
}

func (n *noopConnector) Start(_ string) error {
	if n.onStatus != nil {
		n.onStatus("connected", "Live")
	}
	return nil
}
func (n *noopConnector) Stop() error { return nil }

func TestMainWindowQuickTuneMiniPlayerAndTheme(t *testing.T) {
	a := fynetest.NewTempApp(t)
	store := config.NewMemoryStore()
	cfg, _ := store.Load()

	sess := listener.NewSession(cfg, store)
	defer func() { _ = sess.Close() }()

	sess.SetConnectorFactory(func(_ string, _ func(ev *chat.Event), onStatus func(status string, detail string)) (listener.SlotConnector, error) {
		return &noopConnector{onStatus: onStatus}, nil
	})

	mockEnum := func() ([]audio.DeviceInfo, error) {
		return []audio.DeviceInfo{
			{ID: "dev-1", Name: "Headphones (Stereo)", IsDefault: true},
		}, nil
	}

	mw := NewMainWindow(a, sess, mockEnum)

	// Verify Quick Tune adds a stream slot
	mw.QuickTuneEntry.SetText("https://www.twitch.tv/mocomade")
	fynetest.Tap(mw.TuneInBtn)

	slots := sess.SlotsSnapshot()
	if len(slots) != 1 || slots[0].Config.Channel != "mocomade" {
		t.Fatalf("expected 1 tuned slot for mocomade, got %+v", slots)
	}

	// Verify Platform Selector + Channel Name without platform:channel syntax or @ prefix
	mw.PlatformSelect.SetSelected("YouTube")
	mw.QuickTuneEntry.SetText("MoCoMade")
	fynetest.Tap(mw.TuneInBtn)

	slots = sess.SlotsSnapshot()
	if len(slots) != 2 || slots[1].Config.Platform != "youtube" || slots[1].Config.Channel != "MoCoMade" {
		t.Fatalf("expected 2nd tuned slot for youtube/MoCoMade, got %+v", slots)
	}

	// Verify optional @ prefix is stripped if pasted
	mw.PlatformSelect.SetSelected("YouTube")
	mw.QuickTuneEntry.SetText("@TechCraftLive")
	fynetest.Tap(mw.TuneInBtn)

	slots = sess.SlotsSnapshot()
	if len(slots) != 3 || slots[2].Config.Platform != "youtube" || slots[2].Config.Channel != "TechCraftLive" {
		t.Fatalf("expected 3rd tuned slot for youtube/TechCraftLive without @, got %+v", slots)
	}

	// Verify Channel Avatar Icon generation and toggle
	res := ChannelAvatarResource("twitch", "mocomade", nil)
	if res == nil || len(res.Content()) == 0 {
		t.Fatalf("expected non-empty circular monogram PNG resource")
	}
	mw.channelIconsCk.SetChecked(true)
	if !sess.ConfigSnapshot().Accessibility.ShowChannelIcons {
		t.Fatalf("expected ShowChannelIcons=true after checking Channel Icons toggle")
	}

	// Verify Speak Emotes toggle in main window
	if sess.ConfigSnapshot().Audio.SpeakEmotes {
		t.Fatalf("expected SpeakEmotes=false by default")
	}
	mw.speakEmotesCk.SetChecked(true)
	if !sess.ConfigSnapshot().Audio.SpeakEmotes {
		t.Fatalf("expected SpeakEmotes=true after checking Speak Emotes toggle")
	}
	mw.speakEmotesCk.SetChecked(false)
	if sess.ConfigSnapshot().Audio.SpeakEmotes {
		t.Fatalf("expected SpeakEmotes=false after unchecking Speak Emotes toggle")
	}

	// Verify 1-Click Mini Player toggle
	if mw.IsMiniMode() {
		t.Fatalf("expected initial IsMiniMode() == false")
	}
	mw.ToggleMiniMode()
	if !mw.IsMiniMode() {
		t.Fatalf("expected IsMiniMode() == true after first toggle")
	}
	mw.ToggleMiniMode()
	if mw.IsMiniMode() {
		t.Fatalf("expected IsMiniMode() == false after second toggle")
	}

	// Verify HearsayTheme font scaling, UI scaling & high contrast
	th := NewHearsayTheme(1.5, true)
	baseSize := NewHearsayTheme(1.0, false).Size(theme.SizeNameText)
	scaledSize := th.Size(theme.SizeNameText)
	if scaledSize <= baseSize {
		t.Fatalf("expected scaled font size (%v) > base size (%v)", scaledSize, baseSize)
	}
	mw.uiScaleSel.SetSelected("125%")
	if got := sess.ConfigSnapshot().Accessibility.UIScale; got != "1.25" {
		t.Fatalf("expected UIScale=1.25 after selecting 125%%, got %q", got)
	}

	// Verify Panic Mute button latches and unlatches visual state
	if sess.IsPanicked() {
		t.Fatalf("expected initial IsPanicked() == false")
	}
	fynetest.Tap(mw.panicBtn)
	if !sess.IsPanicked() || mw.panicBtn.Text != "🚨 PANIC MUTED (Unmute)" {
		t.Fatalf("expected latched panic state and button label '🚨 PANIC MUTED (Unmute)', got panicked=%v text=%q", sess.IsPanicked(), mw.panicBtn.Text)
	}
	fynetest.Tap(mw.panicBtn)
	if sess.IsPanicked() || mw.panicBtn.Text != "PANIC MUTE" {
		t.Fatalf("expected unlatched panic state and button label 'PANIC MUTE', got panicked=%v text=%q", sess.IsPanicked(), mw.panicBtn.Text)
	}
}

func TestMainWindowConcurrentUpdatesAndSlotControls(t *testing.T) {
	a := fynetest.NewTempApp(t)
	store := config.NewMemoryStore()
	cfg, _ := store.Load()

	sess := listener.NewSession(cfg, store)
	defer func() { _ = sess.Close() }()

	sess.SetConnectorFactory(func(_ string, _ func(ev *chat.Event), onStatus func(status string, detail string)) (listener.SlotConnector, error) {
		return &noopConnector{onStatus: onStatus}, nil
	})

	mockEnum := func() ([]audio.DeviceInfo, error) {
		return []audio.DeviceInfo{
			{ID: "dev-1", Name: "Headphones (Stereo)", IsDefault: true},
		}, nil
	}

	mw := NewMainWindow(a, sess, mockEnum)

	if err := sess.AddSlot(config.StreamSlotConfig{
		Platform:    "twitch",
		Channel:     "streamer_one",
		DisplayName: "Streamer One",
		Volume:      1.0,
		Pan:         -0.5,
		CrowdFilter: config.FilterSubsVIPsMods,
	}); err != nil {
		t.Fatalf("AddSlot failed: %v", err)
	}

	// Simulate concurrent inbound chat events and UI refreshes under -race
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 10 {
			sess.HandleInboundEvent("twitch:streamer_one", &chat.Event{
				Kind:     chat.EventKindMessage,
				UserName: "SubUser",
				Roles:    []string{"subscriber"},
				Text:     "Testing concurrent live log updates!",
			})
		}
	}()
	<-done

	mw.refreshMixerAndLibrary()
	mw.refreshLog()

	if len(sess.LogSnapshot()) != 10 {
		t.Fatalf("expected 10 log entries, got %d", len(sess.LogSnapshot()))
	}

	// Verify TooltipButton hover and unhover behavior under uiMu without pushing modal PopUp overlays
	if mw.pauseBtn.Tooltip == "" || mw.panicBtn.Tooltip == "" {
		t.Fatalf("expected tooltips on transport and header buttons")
	}
	mw.showTooltip(mw.pauseBtn, mw.pauseBtn.Tooltip)
	if overlays := len(mw.Window.Canvas().Overlays().List()); overlays != 0 {
		t.Fatalf("expected 0 modal canvas overlays when showing tooltip, got %d", overlays)
	}
	mw.hideTooltip(mw.pauseBtn)
}

func TestParseHotkey(t *testing.T) {
	spec, err := ParseHotkey("Ctrl+Shift+P")
	if err != nil {
		t.Fatalf("ParseHotkey failed: %v", err)
	}
	if !spec.Ctrl || !spec.Shift || spec.Key != "P" {
		t.Fatalf("unexpected HotkeySpec: %+v", spec)
	}
	if _, err := ParseHotkey("A"); err == nil {
		t.Fatalf("expected error for unmodified single letter hotkey")
	}
}

func TestChatterVoiceAndSpeedMultiplierResolution(t *testing.T) {
	store := config.NewMemoryStore()
	cfg, _ := store.Load()
	cfg.Audio.DefaultSpeed = 1.20
	_ = store.Save(cfg)

	sess := listener.NewSession(cfg, store)
	defer func() { _ = sess.Close() }()

	// Default chatter with no override uses 1.0x * 1.20 = 1.20
	ev := chat.Event{Platform: "twitch", UserName: "MoCoMade"}
	if got := listener.ResolveChatterSpeed(ev, sess.ConfigSnapshot()); got < 1.199 || got > 1.201 {
		t.Fatalf("expected default chatter speed 1.20, got %v", got)
	}

	// Assign a 1.25x speed multiplier -> 1.20 * 1.25 = 1.50
	sess.AssignChatterVoiceAndSpeed("@MoCoMade", "supertonic:m2", 1.25)
	snap := sess.ConfigSnapshot()
	if gotVoice := snap.Identity.ChatterVoices["mocomade"]; gotVoice != "supertonic:m2" {
		t.Fatalf("expected assigned voice 'supertonic:m2', got %q", gotVoice)
	}
	if gotMult := listener.SelectChatterSpeedMultiplier(ev, snap); gotMult != 1.25 {
		t.Fatalf("expected multiplier 1.25, got %v", gotMult)
	}
	if gotSpd := listener.ResolveChatterSpeed(ev, snap); gotSpd < 1.499 || gotSpd > 1.501 {
		t.Fatalf("expected resolved speed 1.50 (1.20 * 1.25), got %v", gotSpd)
	}
}

func TestUpdateCheckHeaderAndNoOpInTests(t *testing.T) {
	a := fynetest.NewTempApp(t)
	store := config.NewMemoryStore()
	cfg, _ := store.Load()

	sess := listener.NewSession(cfg, store)
	defer func() { _ = sess.Close() }()

	mockEnum := func() ([]audio.DeviceInfo, error) {
		return []audio.DeviceInfo{{ID: "dev-1", Name: "Headphones (Stereo)", IsDefault: true}}, nil
	}

	mw := NewMainWindow(a, sess, mockEnum)
	if mw.updateBtn == nil {
		t.Fatalf("expected mw.updateBtn to be initialized")
	}
	if !mw.updateBtn.Hidden {
		t.Errorf("expected mw.updateBtn to be hidden initially")
	}
	if NewHearsayUpdater() == nil {
		t.Errorf("expected NewHearsayUpdater() to be non-nil")
	}

	called := false
	TriggerManualUpdateCheck(mw.Window, sess, func(_ string) {
		called = true
	})
	if called {
		t.Errorf("expected TriggerManualUpdateCheck to be a no-op under testing.Testing()")
	}
}

func TestScopedIdentityAndUniqueListHelpers(t *testing.T) {
	if got := parseScopedIdentity("twitch:@ViewerAlex"); got != (scopedIdentity{Platform: "twitch", Name: "ViewerAlex"}) {
		t.Fatalf("parseScopedIdentity twitch:@ViewerAlex = %+v", got)
	}
	if got := parseScopedIdentity("@StarlightKai"); got != (scopedIdentity{Name: "StarlightKai"}) {
		t.Fatalf("parseScopedIdentity @StarlightKai = %+v", got)
	}
	if got := formatScopedIdentity(scopedIdentity{Platform: "youtube", Name: "@MoCoMade"}); got != "youtube:MoCoMade" {
		t.Fatalf("formatScopedIdentity = %q, want youtube:MoCoMade", got)
	}
	if got := formatScopedIdentity(scopedIdentity{Name: "@PlainUser"}); got != "PlainUser" {
		t.Fatalf("formatScopedIdentity plain = %q, want PlainUser", got)
	}

	var ids []scopedIdentity
	ids = addUniqueScopedIdentity(ids, scopedIdentity{Platform: "twitch", Name: "@ViewerAlex"})
	ids = addUniqueScopedIdentity(ids, scopedIdentity{Platform: "twitch", Name: "vieweralex"})
	ids = addUniqueScopedIdentity(ids, scopedIdentity{Platform: "youtube", Name: "ViewerAlex"})
	if len(ids) != 2 {
		t.Fatalf("expected 2 unique scoped identities, got %+v", ids)
	}

	var patterns []string
	patterns = addUniqueListItem(patterns, "  (hi, hello) nana  ", true)
	patterns = addUniqueListItem(patterns, "(HI, HELLO) NANA", true)
	patterns = addUniqueListItem(patterns, "nana", true)
	want := []string{"(hi, hello) nana", "nana"}
	if !slices.Equal(patterns, want) {
		t.Fatalf("addUniqueListItem = %#v, want %#v", patterns, want)
	}
}

func TestLiveLogMultiLineWrappingAndScales(t *testing.T) {
	a := fynetest.NewTempApp(t)
	store := config.NewMemoryStore()
	cfg, _ := store.Load()

	sess := listener.NewSession(cfg, store)
	defer func() { _ = sess.Close() }()

	sess.SetConnectorFactory(func(_ string, _ func(ev *chat.Event), onStatus func(status string, detail string)) (listener.SlotConnector, error) {
		return &noopConnector{onStatus: onStatus}, nil
	})
	mockEnum := func() ([]audio.DeviceInfo, error) {
		return []audio.DeviceInfo{{ID: "dev-1", Name: "Headphones", IsDefault: true}}, nil
	}

	mw := NewMainWindow(a, sess, mockEnum)
	mw.Window.Resize(fyne.NewSize(1280, 800))
	mw.Window.Show()

	// Pause speechWorker so fynetest.DoFromGoroutine does not mutate UI labels concurrently with SetTheme.
	if !sess.TogglePause() {
		t.Fatalf("expected TogglePause() to pause session")
	}

	if err := sess.AddSlot(config.StreamSlotConfig{
		Platform: "twitch",
		Channel:  "mocomade",
		Volume:   1.0,
	}); err != nil {
		t.Fatalf("AddSlot: %v", err)
	}

	shortMsg := "KEKW"
	mediumMsg := "Audio levels sound super crisp tonight, love the left/right pan separation across both streams."
	longMsg := "Welcome everyone to tonight's multi-stream co-op session! Remember to check the tournament bracket predictions before round two starts, and let us know in chat if the music level or voice balance needs a tiny tweak at any point during the run."
	unbrokenURLMsg := "https://www.twitch.tv/super_long_channel_identifier/clip/AmazingPlayWithNoSpaces1234567890"

	for _, ev := range []chat.Event{
		{Kind: chat.EventKindMessage, Platform: "twitch", Channel: "mocomade", UserName: "ShortUser", Text: shortMsg},
		{Kind: chat.EventKindMessage, Platform: "twitch", Channel: "mocomade", UserName: "MediumUser", Text: mediumMsg},
		{Kind: chat.EventKindMessage, Platform: "twitch", Channel: "mocomade", UserName: "ExtremelyLongChatterHandle_2026", Text: longMsg},
		{Kind: chat.EventKindMessage, Platform: "twitch", Channel: "mocomade", UserName: "LinkUser", Text: unbrokenURLMsg},
	} {
		e := ev
		sess.HandleInboundEvent("twitch:mocomade", &e)
	}

	// Verify multi-line and monotonic scaling across 100%, 125%, 150%, 175%.
	var prevLongH float32
	for _, scaleLabel := range []string{"100%", "125%", "150%", "175%"} {
		mw.fontScaleSel.SetSelected(scaleLabel)
		mw.syncLogHeights(580)
		mw.logLayoutMu.Lock()
		hURL := mw.lastLogHeights[0]
		hLong := mw.lastLogHeights[1]
		hMed := mw.lastLogHeights[2]
		hShort := mw.lastLogHeights[3]
		mw.logLayoutMu.Unlock()

		if hLong <= hShort+20 {
			t.Fatalf("scale %s: expected multi-line height (%v) > single-line (%v)+20", scaleLabel, hLong, hShort)
		}
		if hMed <= hShort {
			t.Fatalf("scale %s: expected 2-line height (%v) > single-line (%v)", scaleLabel, hMed, hShort)
		}
		if hURL < hShort {
			t.Fatalf("scale %s: expected unbroken URL height (%v) >= short (%v)", scaleLabel, hURL, hShort)
		}
		if prevLongH > 0 && hLong <= prevLongH {
			t.Fatalf("scale %s: expected long row height (%v) > previous scale (%v)", scaleLabel, hLong, prevLongH)
		}
		prevLongH = hLong
	}

	// Reset to 100% and verify narrower width increases wrapped height & shifting works when a new short message arrives.
	mw.fontScaleSel.SetSelected("100%")
	wideLongH := mw.measureLogRowHeight(longMsg, 580)
	narrowLongH := mw.measureLogRowHeight(longMsg, 440)
	if narrowLongH <= wideLongH {
		t.Fatalf("expected narrow row height (%v) > wide row height (%v)", narrowLongH, wideLongH)
	}

	// Insert a new 1-line message at index 0 -> previous long message moves cleanly without stale height cache collision.
	sess.HandleInboundEvent("twitch:mocomade", &chat.Event{
		Kind:     chat.EventKindMessage,
		Platform: "twitch",
		Channel:  "mocomade",
		UserName: "NewestUser",
		Text:     "GG!",
	})
	mw.refreshLog()
	mw.logLayoutMu.Lock()
	newestShort := mw.lastLogHeights[0]
	shiftedURL := mw.lastLogHeights[1]
	shiftedLong := mw.lastLogHeights[2]
	mw.logLayoutMu.Unlock()
	if shiftedLong <= newestShort+20 || shiftedURL < newestShort {
		t.Fatalf("unexpected heights after new message prepended: newest=%v url=%v long=%v", newestShort, shiftedURL, shiftedLong)
	}

	// Verify long username truncation fits cleanly inside narrow container widths.
	fitted := fitTextEllipsis("ExtremelyLongChatterHandle_2026:", 95, theme.TextSize(), fyne.TextStyle{Bold: true})
	if !strings.HasSuffix(fitted, "…") {
		t.Fatalf("expected truncated chatter name with ellipsis, got %q", fitted)
	}
	if gotW := fyne.MeasureText(fitted, theme.TextSize(), fyne.TextStyle{Bold: true}).Width; gotW > 95 {
		t.Fatalf("expected fitted width %v <= 95 for %q", gotW, fitted)
	}

	// Verify Mini Player banner caps ultra-long chat messages cleanly.
	veryLongBanner := strings.Repeat("SuperLongLiveChatMessage ", 20)
	mw.setStatusBannerText(veryLongBanner)
	if gotLen := len([]rune(mw.miniNowSpeakingLbl.Text)); gotLen > 115 || !strings.HasSuffix(mw.miniNowSpeakingLbl.Text, "…") {
		t.Fatalf("expected Mini Player ticker capped to <=115 runes with ellipsis, got len=%d text=%q", gotLen, mw.miniNowSpeakingLbl.Text)
	}
}
