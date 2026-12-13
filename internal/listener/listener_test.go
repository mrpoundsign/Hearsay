package listener

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mrpoundsign/Hearsay/internal/config"
	"github.com/mrpoundsign/TownCrier/pkg/audio"
	"github.com/mrpoundsign/TownCrier/pkg/chat"
	"github.com/mrpoundsign/TownCrier/pkg/tts"
)

func TestParseTargetInput(t *testing.T) {
	cases := []struct {
		raw      string
		fallback string
		wantPlat string
		wantChan string
	}{
		{"https://www.twitch.tv/mocomade", "twitch", "twitch", "mocomade"},
		{"twitch.tv/cohhcarnage/chat", "youtube", "twitch", "cohhcarnage"},
		{"https://www.youtube.com/watch?v=dQw4w9WgXcQ", "twitch", "youtube", "dQw4w9WgXcQ"},
		{"https://youtu.be/abc123XYZ", "twitch", "youtube", "abc123XYZ"},
		{"https://www.youtube.com/@MoCoMade/live", "twitch", "youtube", "MoCoMade"},
		{"https://kick.com/xqc", "twitch", "kick", "xqc"},
		{"https://www.tiktok.com/@creator_handle/live", "twitch", "tiktok", "creator_handle"},
		{"yt:@SomeCreator", "twitch", "youtube", "SomeCreator"},
		{"MoCoMade", "youtube", "youtube", "MoCoMade"},
		{"@MoCoMade", "youtube", "youtube", "MoCoMade"},
		{"kick:somekickstreamer", "twitch", "kick", "somekickstreamer"},
		{"tiktok:@ttstreamer", "twitch", "tiktok", "ttstreamer"},
		{"barechannel", "twitch", "twitch", "barechannel"},
	}

	for _, tc := range cases {
		plat, ch, err := ParseTargetInput(tc.raw, tc.fallback)
		if err != nil {
			t.Fatalf("ParseTargetInput(%q) unexpected error: %v", tc.raw, err)
		}
		if plat != tc.wantPlat || ch != tc.wantChan {
			t.Errorf("ParseTargetInput(%q) = (%q, %q), want (%q, %q)", tc.raw, plat, ch, tc.wantPlat, tc.wantChan)
		}
	}
}

func TestCrowdControllerFilteringAndPriorityBypass(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Identity.MyUsernames = []string{"BlindViewer", "mrpoundsign", "youtube:@MyYTHandle"}
	cfg.Identity.PriorityChatters = []string{"BestFriend"}
	cfg.Identity.IgnoredChatters = []string{"ToxicUser"}
	cfg.Crowd.ChatterCooldownSec = 10
	cfg.Crowd.SkipShortSpam = true

	slot := config.StreamSlotConfig{
		Platform:    "twitch",
		Channel:     "streamer_one",
		Volume:      1.0,
		CrowdFilter: config.FilterSubsVIPsMods,
	}

	cc := NewCrowdController()
	now := time.Now()

	// 0. Listener's own messages (matching MyUsernames case-insensitively or with @) are skipped (Reason="own_message")
	resOwn := cc.Evaluate(chat.Event{
		Platform:    "twitch",
		Kind:        chat.EventKindMessage,
		UserName:    "MrPoundsign",
		DisplayName: "MrPoundsign",
		Roles:       []string{"subscriber"},
		Text:        "I am typing in chat myself!",
	}, "I am typing in chat myself!", slot, cfg, now)
	if resOwn.Allow || resOwn.Reason != "own_message" {
		t.Fatalf("expected own_message rejection for MrPoundsign, got %+v", resOwn)
	}

	// Platform-scoped username (youtube:@MyYTHandle) should NOT trigger @mention on Twitch
	resOtherPlatMention := cc.Evaluate(chat.Event{
		Platform: "twitch",
		Kind:     chat.EventKindMessage,
		UserName: "RandomViewer",
		Text:     "Hey @MyYTHandle are you here?",
	}, "Hey @MyYTHandle are you here?", slot, cfg, now)
	if resOtherPlatMention.IsMention || resOtherPlatMention.Allow {
		t.Fatalf("expected youtube-scoped @MyYTHandle mention to be ignored on twitch, got %+v", resOtherPlatMention)
	}

	// 1. Muted chatter is dropped
	res := cc.Evaluate(chat.Event{
		Kind:     chat.EventKindMessage,
		UserName: "ToxicUser",
		Roles:    []string{"subscriber"},
		Text:     "Hello everyone in chat!",
	}, "Hello everyone in chat!", slot, cfg, now)
	if res.Allow || res.Reason != "muted_chatter" {
		t.Fatalf("expected muted_chatter rejection, got %+v", res)
	}

	// 2. Non-sub normal viewer is rejected by FilterSubsVIPsMods
	res = cc.Evaluate(chat.Event{
		Kind:     chat.EventKindMessage,
		UserName: "RandomViewer",
		Text:     "This is a full sentence from a non-sub",
	}, "This is a full sentence from a non-sub", slot, cfg, now)
	if res.Allow || res.Reason != "role_filter_subs_vips_mods" {
		t.Fatalf("expected role_filter_subs_vips_mods rejection, got %+v", res)
	}

	// 3. Mention of MyUsernames by a non-sub BYPASSES role filter and marks IsMention=true
	res = cc.Evaluate(chat.Event{
		Kind:     chat.EventKindMessage,
		UserName: "RandomViewer",
		Text:     "Hey @BlindViewer what do you think of this boss fight?",
	}, "Hey @BlindViewer what do you think of this boss fight?", slot, cfg, now)
	if !res.Allow || !res.IsMention || !res.IsPriority {
		t.Fatalf("expected @mention priority bypass, got %+v", res)
	}

	// 4. Priority friend bypasses role filter
	res = cc.Evaluate(chat.Event{
		Kind:     chat.EventKindMessage,
		UserName: "BestFriend",
		Text:     "LUL", // Even short message from priority friend bypasses spam filter
	}, "LUL", slot, cfg, now)
	if !res.Allow || !res.IsPriority {
		t.Fatalf("expected priority friend bypass, got %+v", res)
	}

	// 5. Subscriber sending hype spam "LUL LUL" is dropped by SkipShortSpam
	res = cc.Evaluate(chat.Event{
		Kind:     chat.EventKindMessage,
		UserName: "SubChatter",
		Roles:    []string{"subscriber"},
		Text:     "LUL LUL",
	}, "LUL LUL", slot, cfg, now)
	if res.Allow || res.Reason != "short_hype_spam" {
		t.Fatalf("expected short_hype_spam rejection, got %+v", res)
	}

	// 6. Subscriber sending real sentence is allowed once, then rate-limited by ChatterCooldownSec
	res = cc.Evaluate(chat.Event{
		Kind:     chat.EventKindMessage,
		UserName: "SubChatter",
		Roles:    []string{"subscriber"},
		Text:     "That dodge timing was incredible!",
	}, "That dodge timing was incredible!", slot, cfg, now)
	if !res.Allow {
		t.Fatalf("expected subscriber message to be allowed, got %+v", res)
	}

	res2 := cc.Evaluate(chat.Event{
		Kind:     chat.EventKindMessage,
		UserName: "SubChatter",
		Roles:    []string{"subscriber"},
		Text:     "Here is a second message two seconds later",
	}, "Here is a second message two seconds later", slot, cfg, now.Add(2*time.Second))
	if res2.Allow || res2.Reason != "chatter_cooldown" {
		t.Fatalf("expected chatter_cooldown rejection, got %+v", res2)
	}

	// 7. Follow event (no text) is muted by default
	resFollow := cc.Evaluate(chat.Event{
		Kind:     chat.EventKindFollow,
		UserName: "NewFollower",
	}, "", slot, cfg, now.Add(20*time.Second))
	if resFollow.Allow || resFollow.Reason != "no_text_event" {
		t.Fatalf("expected no_text_event rejection for follow, got %+v", resFollow)
	}
}

func TestSelectChatterVoiceAndSmartChannelSwitch(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Audio.HashChatterVoices = true
	cfg.Audio.SpeakChannelOnSwitch = true
	cfg.Audio.SpeakNames = true
	cfg.Identity.ChatterVoices["specialuser"] = "supertonic:m5"

	slotA := config.StreamSlotConfig{
		Platform:    "twitch",
		Channel:     "streamer_a",
		DisplayName: "Streamer A",
	}
	slotB := config.StreamSlotConfig{
		Platform:    "twitch",
		Channel:     "streamer_b",
		DisplayName: "Streamer B",
	}

	ev1 := chat.Event{Platform: "twitch", UserName: "Alice", DisplayName: "Alice", Text: "Hello there"}
	v1 := SelectChatterVoice(ev1, slotA, cfg, DefaultSupertonicVoicePool)
	v2 := SelectChatterVoice(ev1, slotA, cfg, DefaultSupertonicVoicePool)
	if v1 == "" || v1 != v2 {
		t.Fatalf("expected deterministic voice hash for Alice, got %q and %q", v1, v2)
	}
	if chat.ClassifyVoiceGender(v1) != chat.GenderFeminine {
		t.Fatalf("expected feminine voice for Alice with SmartGenderVoices=true, got %q", v1)
	}

	evMasc := chat.Event{Platform: "twitch", UserName: "mrpoundsign", DisplayName: "MrPoundSign", Text: "Testing"}
	vMasc := SelectChatterVoice(evMasc, slotA, cfg, DefaultSupertonicVoicePool)
	if chat.ClassifyVoiceGender(vMasc) != chat.GenderMasculine {
		t.Fatalf("expected masculine voice for MrPoundSign with SmartGenderVoices=true, got %q", vMasc)
	}
	if len(cfg.Identity.ChatterVoices) != 1 {
		t.Fatalf("expected ChatterVoices map not to be mutated by auto-hashing, got %d entries", len(cfg.Identity.ChatterVoices))
	}

	// Exclude all masculine voices except supertonic:m4
	cfg.Audio.DisabledChatterVoices = []string{"supertonic:m1", "supertonic:m2", "supertonic:m3", "supertonic:m5"}
	if gotPerm := SelectChatterVoice(evMasc, slotA, cfg, DefaultSupertonicVoicePool); gotPerm != "supertonic:m4" {
		t.Fatalf("expected only permitted masculine voice supertonic:m4, got %q", gotPerm)
	}
	cfg.Audio.DisabledChatterVoices = nil

	evOverride := chat.Event{Platform: "twitch", UserName: "SpecialUser", Text: "Custom voice"}
	if got := SelectChatterVoice(evOverride, slotA, cfg, DefaultSupertonicVoicePool); got != "supertonic:m5" {
		t.Fatalf("expected explicit chatter voice supertonic:m5, got %q", got)
	}

	// Smart channel-switch prefix when watching 2 streams:
	spoken1, lastSlot := FormatSpokenText(ev1, "First message", slotA, cfg, 2, "")
	if !strings.HasPrefix(spoken1, "Streamer A, Alice: First message") {
		t.Fatalf("expected channel prefix on first message, got %q", spoken1)
	}

	// Second consecutive message from the SAME channel should NOT repeat "Streamer A, "
	spoken2, lastSlot := FormatSpokenText(ev1, "Second message", slotA, cfg, 2, lastSlot)
	if strings.HasPrefix(spoken2, "Streamer A,") || spoken2 != "Alice: Second message" {
		t.Fatalf("expected no channel prefix on consecutive message from same channel, got %q", spoken2)
	}

	// Message from Streamer B SHOULD announce "Streamer B, "
	spoken3, _ := FormatSpokenText(ev1, "Over on B", slotB, cfg, 2, lastSlot)
	if !strings.HasPrefix(spoken3, "Streamer B, Alice: Over on B") {
		t.Fatalf("expected channel prefix when switching to Streamer B, got %q", spoken3)
	}

	// Consecutive speaker coalescing within CoalesceSeconds (30s):
	now := time.Now()
	cfg.Audio.CoalesceSeconds = 30
	spFirst, slotAfter1, spkAfter1, coal1 := FormatSpokenTextWithCoalesce(ev1, "Part one", slotA, cfg, 1, "", "", time.Time{}, now)
	if coal1 || spFirst != "Alice: Part one" {
		t.Fatalf("expected non-coalesced first message 'Alice: Part one', got %q (coal=%v)", spFirst, coal1)
	}
	spSecond, _, _, coal2 := FormatSpokenTextWithCoalesce(ev1, "and part two", slotA, cfg, 1, slotAfter1, spkAfter1, now, now.Add(5*time.Second))
	if !coal2 || spSecond != "and part two" {
		t.Fatalf("expected coalesced follow-up 'and part two' without repeating username, got %q (coal=%v)", spSecond, coal2)
	}

	// Username naturalizer enabled by default, can be toggled off
	evRawHandle := chat.Event{Platform: "twitch", UserName: "xx_darkknight99_xx", DisplayName: "xX_DarkKnight99_Xx", Text: "Good game"}
	spNat, _ := FormatSpokenText(evRawHandle, "Good game", slotA, cfg, 1, "")
	if spNat != "Dark Knight 99: Good game" {
		t.Fatalf("expected naturalized speaker 'Dark Knight 99: Good game', got %q", spNat)
	}
	cfg.Audio.NaturalizeNames = false
	spRaw, _ := FormatSpokenText(evRawHandle, "Good game", slotA, cfg, 1, "")
	if spRaw != "xX_DarkKnight99_Xx: Good game" {
		t.Fatalf("expected raw speaker 'xX_DarkKnight99_Xx: Good game' when NaturalizeNames=false, got %q", spRaw)
	}
	cfg.Audio.NaturalizeNames = true

	// User chat color extraction & dark-theme readability clamping
	kickRaw := map[string]any{
		"sender": map[string]any{
			"identity": map[string]any{
				"color": "#53FC18",
			},
		},
	}
	if gotCol := ExtractUserColor(chat.Event{Platform: "kick", Raw: kickRaw}); gotCol != "#53FC18" {
		t.Fatalf("expected extracted Kick color #53FC18, got %q", gotCol)
	}
	if clamped := ResolveChatterColorHex("twitch", "Alice", "#000080"); clamped == "#000080" || clamped == "" {
		t.Fatalf("expected dark navy #000080 to be lightness-clamped for dark theme, got %q", clamped)
	}
}

type mockConnector struct {
	startedTarget string
	stopped       bool
	onStatus      func(status string, detail string)
}

func (m *mockConnector) Start(target string) error {
	m.startedTarget = target
	if m.onStatus != nil {
		m.onStatus("connected", "Live")
	}
	return nil
}

func (m *mockConnector) Stop() error {
	m.stopped = true
	return nil
}

type mockPlayer struct {
	mu      sync.Mutex
	plays   []audio.PlayOptions
	aborted bool
}

func (p *mockPlayer) Play(samples []float32, sampleRate int) error {
	return p.PlayWithOptions(samples, sampleRate, audio.PlayOptions{Gain: 1.0, Pan: 0.0})
}

func (p *mockPlayer) PlayWithOptions(_ []float32, _ int, opts audio.PlayOptions) error {
	p.mu.Lock()
	p.plays = append(p.plays, opts)
	p.mu.Unlock()
	return nil
}

func (p *mockPlayer) Abort() {
	p.mu.Lock()
	p.aborted = true
	p.mu.Unlock()
}

func (p *mockPlayer) Pause()                                  {}
func (p *mockPlayer) Resume()                                 {}
func (p *mockPlayer) ResumeFromSentenceStart()                {}
func (p *mockPlayer) RewindSentence()                         {}
func (p *mockPlayer) IsPaused() bool                          { return false }
func (p *mockPlayer) MarkSentenceBoundary()                   {}
func (p *mockPlayer) Stop()                                   { p.Abort() }
func (p *mockPlayer) PanicStop()                              { p.Abort() }
func (p *mockPlayer) ResetPanic()                             {}
func (p *mockPlayer) SwitchDevice(_ string) error             { return nil }
func (p *mockPlayer) SetVolume(_ float32)                     {}
func (p *mockPlayer) Volume() float32                         { return 1.0 }
func (p *mockPlayer) IsPlaying() bool                         { return false }
func (p *mockPlayer) Close() error                            { return nil }
func (p *mockPlayer) SetFallbackListener(_ func(reason string)) {}

type mockTTSEngine struct{}

func (e *mockTTSEngine) Synthesize(_ string, _ string, _ float32) ([]float32, int, error) {
	return []float32{0.1, -0.1, 0.2, -0.2}, 24000, nil
}
func (e *mockTTSEngine) Voices() []string { return DefaultSupertonicVoicePool }
func (e *mockTTSEngine) NumSpeakers() int { return len(DefaultSupertonicVoicePool) }
func (e *mockTTSEngine) Close() error     { return nil }

func TestMultiStreamSessionEndToEnd(t *testing.T) {
	store := config.NewMemoryStore()
	cfg, _ := store.Load()
	cfg.Identity.MyUsernames = []string{"ViewerHero"}

	sess := NewSession(cfg, store)
	defer func() { _ = sess.Close() }()

	sess.SetConnectorFactory(func(_ string, _ func(ev *chat.Event), onStatus func(status string, detail string)) (SlotConnector, error) {
		return &mockConnector{onStatus: onStatus}, nil
	})

	player := &mockPlayer{}
	sess.SetPlayer(player)
	sess.SetEngine(&mockTTSEngine{})

	// Add 2 simultaneous Twitch co-streams panned Left (-0.8) and Right (+0.8)
	if err := sess.AddSlot(config.StreamSlotConfig{
		Platform:    "twitch",
		Channel:     "costreamer_left",
		DisplayName: "LeftStream",
		Volume:      0.9,
		Pan:         -0.8,
	}); err != nil {
		t.Fatalf("AddSlot left failed: %v", err)
	}
	if err := sess.AddSlot(config.StreamSlotConfig{
		Platform:    "twitch",
		Channel:     "costreamer_right",
		DisplayName: "RightStream",
		Volume:      1.1,
		Pan:         0.8,
	}); err != nil {
		t.Fatalf("AddSlot right failed: %v", err)
	}

	// Send a message on LeftStream and a @mention on RightStream
	sess.HandleInboundEvent("twitch:costreamer_left", &chat.Event{
		Kind:     chat.EventKindMessage,
		UserName: "ChatterOne",
		Text:     "Great teamwork on the left flank!",
	})
	sess.HandleInboundEvent("twitch:costreamer_right", &chat.Event{
		Kind:     chat.EventKindMessage,
		UserName: "ChatterTwo",
		Text:     "Hey @ViewerHero watch out on the right!",
	})

	// Wait for speech worker to finish speaking both entries
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		logs := sess.LogSnapshot()
		if len(logs) >= 2 && logs[0].Status == StatusSpoken && logs[1].Status == StatusSpoken {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	logs := sess.LogSnapshot()
	if len(logs) != 2 {
		t.Fatalf("expected 2 log entries, got %d", len(logs))
	}
	if logs[0].Status != StatusSpoken || logs[1].Status != StatusSpoken {
		t.Fatalf("expected both entries spoken, got %s and %s", logs[0].Status, logs[1].Status)
	}
	if !logs[1].IsMention {
		t.Fatalf("expected second entry to be marked IsMention=true")
	}

	player.mu.Lock()
	playCount := len(player.plays)
	player.mu.Unlock()
	if playCount < 3 {
		// At least: Left TTS + Right Mention Earcon + Right TTS
		t.Fatalf("expected at least 3 PlayWithOptions calls (including mention earcon), got %d", playCount)
	}

	// Save active slots as a Lineup and verify persistence
	lineup, err := sess.SaveCurrentAsLineup("Co-Stream Setup")
	if err != nil {
		t.Fatalf("SaveCurrentAsLineup failed: %v", err)
	}
	if len(lineup.Slots) != 2 {
		t.Fatalf("expected 2 slots in saved lineup, got %d", len(lineup.Slots))
	}
}

func TestCrowdControllerCopypastaAndASCIIArt(t *testing.T) {
	cfg := config.DefaultConfig()
	cc := NewCrowdController()
	slot := config.StreamSlotConfig{
		Platform: "twitch",
		Channel:  "streamer",
	}
	now := time.Now()
	pasta := "I saw the streamer at the grocery store yesterday and he told me to subscribe!"

	// 1. First occurrence of copypasta is allowed
	res1 := cc.Evaluate(chat.Event{
		Kind:     chat.EventKindMessage,
		UserName: "viewer1",
		Text:     pasta,
	}, pasta, slot, cfg, now)
	if !res1.Allow {
		t.Fatalf("expected first copypasta occurrence to be allowed, got reason=%q", res1.Reason)
	}

	// 2. Second occurrence from another user within 30s is suppressed with reason "copypasta"
	res2 := cc.Evaluate(chat.Event{
		Kind:     chat.EventKindMessage,
		UserName: "viewer2",
		Text:     pasta,
	}, pasta+"!!!", slot, cfg, now.Add(5*time.Second))
	if res2.Allow || res2.Reason != "copypasta" {
		t.Fatalf("expected second copypasta occurrence to be suppressed with reason 'copypasta', got allow=%v reason=%q", res2.Allow, res2.Reason)
	}

	// 3. Priority friend bypasses copypasta filter
	cfg.Identity.PriorityChatters = []string{"bestfriend"}
	res3 := cc.Evaluate(chat.Event{
		Kind:     chat.EventKindMessage,
		UserName: "bestfriend",
		Text:     pasta,
	}, pasta, slot, cfg, now.Add(6*time.Second))
	if !res3.Allow || !res3.IsPriority {
		t.Fatalf("expected priority friend to bypass copypasta filter, got %+v", res3)
	}

	// 4. Bot commands (!lurk) are ignored by default even from moderators/priority chatters
	resCmd := cc.Evaluate(chat.Event{
		Kind:     chat.EventKindMessage,
		UserName: "bestfriend",
		Roles:    []string{"moderator"},
		Text:     "!lurk see you in a bit",
	}, "!lurk see you in a bit", slot, cfg, now.Add(7*time.Second))
	if resCmd.Allow || resCmd.Reason != "bot_command" {
		t.Fatalf("expected !lurk to be suppressed with reason 'bot_command', got %+v", resCmd)
	}

	// 5. Disabling IgnoreBotCommands allows !lurk
	cfg.Crowd.IgnoreBotCommands = false
	resCmdAllowed := cc.Evaluate(chat.Event{
		Kind:     chat.EventKindMessage,
		UserName: "bestfriend",
		Text:     "!lurk see you in a bit",
	}, "!lurk see you in a bit", slot, cfg, now.Add(8*time.Second))
	if !resCmdAllowed.Allow {
		t.Fatalf("expected !lurk to be allowed when IgnoreBotCommands=false, got %+v", resCmdAllowed)
	}

	// 6. Session-level IgnoreKnownBots drops Nightbot by default, allows when disabled or in PriorityChatters
	store := config.NewMemoryStore()
	sessCfg, _ := store.Load()
	sess := NewSession(sessCfg, store)
	defer func() { _ = sess.Close() }()
	sess.SetConnectorFactory(func(_ string, _ func(ev *chat.Event), onStatus func(status string, detail string)) (SlotConnector, error) {
		return &mockConnector{onStatus: onStatus}, nil
	})
	_ = sess.AddSlot(slot)

	sess.HandleInboundEvent("twitch:streamer", &chat.Event{
		Kind:     chat.EventKindMessage,
		UserName: "Nightbot",
		Text:     "Follow the channel on Twitter!",
	})
	if len(sess.LogSnapshot()) != 0 {
		t.Fatalf("expected Nightbot message to be ignored when IgnoreKnownBots=true, got %d log entries", len(sess.LogSnapshot()))
	}

	if err := sess.UpdateConfig(func(c *config.Config) {
		c.Crowd.IgnoreKnownBots = false
	}); err != nil {
		t.Fatalf("UpdateConfig failed: %v", err)
	}
	sess.HandleInboundEvent("twitch:streamer", &chat.Event{
		Kind:     chat.EventKindMessage,
		UserName: "Nightbot",
		Text:     "Follow the channel on Twitter!",
	})
	if len(sess.LogSnapshot()) != 1 {
		t.Fatalf("expected Nightbot message to be logged when IgnoreKnownBots=false, got %d log entries", len(sess.LogSnapshot()))
	}
}

func TestIsShortHypeSpamPausePunctuation(t *testing.T) {
	for _, msg := range []string{"GG…", "LUL—"} {
		if !IsShortHypeSpam(msg) {
			t.Errorf("expected IsShortHypeSpam(%q) to be true", msg)
		}
	}
}

func TestSessionTranslationIgnorePhrases(t *testing.T) {
	var apiHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		apiHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"translatedText": "Hello friends, how are you?",
		})
	}))
	defer srv.Close()

	store := config.NewMemoryStore()
	cfg, _ := store.Load()
	cfg.Audio.SpeakNames = false
	cfg.Translation.Enabled = true
	cfg.Translation.Provider = "libretranslate"
	cfg.Translation.TargetLang = "en"
	cfg.Translation.MinConfidence = 0.65
	cfg.Translation.EndpointURL = srv.URL
	cfg.Translation.IgnorePhrases = []string{"(hi, hello) nana"}
	_ = store.Save(cfg)

	sess := NewSession(cfg, store)
	defer func() { _ = sess.Close() }()
	sess.translator.SetHTTPClient(srv.Client())
	sess.SetConnectorFactory(func(_ string, _ func(ev *chat.Event), onStatus func(status string, detail string)) (SlotConnector, error) {
		return &mockConnector{onStatus: onStatus}, nil
	})
	_ = sess.AddSlot(config.StreamSlotConfig{Platform: "twitch", Channel: "nana_stream", Volume: 1.0})

	// 1. Ignored phrase variant ("hiii nanaaa") skips translation completely (0 API hits)
	sess.HandleInboundEvent("twitch:nana_stream", &chat.Event{
		Kind:     chat.EventKindMessage,
		UserName: "viewer1",
		Text:     "hiii nanaaa!!",
	})
	if apiHits.Load() != 0 {
		t.Fatalf("expected 0 API hits for ignored phrase, got %d", apiHits.Load())
	}
	logs := sess.LogSnapshot()
	if len(logs) != 1 || logs[0].SpokenText != "hii nanaa!" {
		t.Fatalf("unexpected log entry for ignored phrase: %+v", logs)
	}

	// 2. Genuine foreign chat message is still translated normally
	sess.HandleInboundEvent("twitch:nana_stream", &chat.Event{
		Kind:     chat.EventKindMessage,
		UserName: "viewer2",
		Text:     "Hola amigos, ¿cómo están hoy?",
	})
	if apiHits.Load() != 1 {
		t.Fatalf("expected 1 API hit for Spanish message, got %d", apiHits.Load())
	}
	logs = sess.LogSnapshot()
	if len(logs) != 2 || logs[1].SpokenText != "Hello friends, how are you?" {
		t.Fatalf("expected translated Spanish message in log, got %+v", logs)
	}
}

func TestLogEntryPreservesTikTokHandleAndDisplayName(t *testing.T) {
	store := config.NewMemoryStore()
	cfg, _ := store.Load()
	sess := NewSession(cfg, store)
	defer func() { _ = sess.Close() }()

	sess.SetConnectorFactory(func(_ string, _ func(ev *chat.Event), onStatus func(status string, detail string)) (SlotConnector, error) {
		return &mockConnector{onStatus: onStatus}, nil
	})
	_ = sess.AddSlot(config.StreamSlotConfig{
		Platform: "tiktok",
		Channel:  "ttcreator",
		Volume:   1.0,
	})

	sess.HandleInboundEvent("tiktok:ttcreator", &chat.Event{
		Kind:        chat.EventKindMessage,
		Platform:    "tiktok",
		Channel:     "ttcreator",
		UserID:      "7001234567890",
		UserName:    "real.viewer_99",
		DisplayName: "Sarah ✨",
		Text:        "Hi from TikTok!",
	})

	sess.HandleInboundEvent("tiktok:ttcreator", &chat.Event{
		Kind:        chat.EventKindMessage,
		Platform:    "tiktok",
		Channel:     "ttcreator",
		UserID:      "7001234567891",
		UserName:    "",
		DisplayName: "Cool Viewer",
		Text:        "Display name only fallback!",
	})

	logs := sess.LogSnapshot()
	if len(logs) != 2 {
		t.Fatalf("expected 2 log entries, got %d", len(logs))
	}

	first := logs[0]
	if first.UserName != "real.viewer_99" {
		t.Errorf("first.UserName = %q, want %q", first.UserName, "real.viewer_99")
	}
	if first.DisplayName != "Sarah ✨" {
		t.Errorf("first.DisplayName = %q, want %q", first.DisplayName, "Sarah ✨")
	}
	if got := first.EffectiveDisplayName(); got != "Sarah ✨" {
		t.Errorf("first.EffectiveDisplayName() = %q, want %q", got, "Sarah ✨")
	}
	if got := first.ProfileHandle(); got != "real.viewer_99" {
		t.Errorf("first.ProfileHandle() = %q, want %q", got, "real.viewer_99")
	}
	if got := ProfileURL(first.Platform, first.ProfileHandle(), first.UserID); got != "https://www.tiktok.com/@real.viewer_99" {
		t.Errorf("ProfileURL(first) = %q, want %q", got, "https://www.tiktok.com/@real.viewer_99")
	}

	second := logs[1]
	if got := ProfileURL(second.Platform, second.ProfileHandle(), second.UserID); got != "" {
		t.Errorf("ProfileURL(second) = %q, want empty string for display-name-only fallback", got)
	}
}

func TestHandleInboundEvent_DropsSilentNoTextEventsFromLiveLog(t *testing.T) {
	store := config.NewMemoryStore()
	cfg, _ := store.Load()
	sess := NewSession(cfg, store)
	defer func() { _ = sess.Close() }()

	sess.SetConnectorFactory(func(_ string, _ func(ev *chat.Event), onStatus func(status string, detail string)) (SlotConnector, error) {
		return &mockConnector{onStatus: onStatus}, nil
	})
	_ = sess.AddSlot(config.StreamSlotConfig{
		Platform: "tiktok",
		Channel:  "ttcreator",
		Volume:   1.0,
	})

	sess.HandleInboundEvent("tiktok:ttcreator", &chat.Event{
		Kind:        chat.EventKindLike,
		Platform:    "tiktok",
		Channel:     "ttcreator",
		UserID:      "700999",
		UserName:    "neukenleven",
		DisplayName: "\uFE0F",
		Count:       15,
	})
	sess.HandleInboundEvent("tiktok:ttcreator", &chat.Event{
		Kind:        chat.EventKindFollow,
		Platform:    "tiktok",
		Channel:     "ttcreator",
		UserID:      "700998",
		UserName:    "follower1",
		DisplayName: "Follower One",
	})

	if logs := sess.LogSnapshot(); len(logs) != 0 {
		t.Fatalf("expected silent no_text_event items not to pollute live log, got %d entries: %+v", len(logs), logs)
	}
}

func TestHandleInboundEvent_InvisibleDisplayNameFallsBackToHandle(t *testing.T) {
	store := config.NewMemoryStore()
	cfg, _ := store.Load()
	sess := NewSession(cfg, store)
	defer func() { _ = sess.Close() }()

	sess.SetConnectorFactory(func(_ string, _ func(ev *chat.Event), onStatus func(status string, detail string)) (SlotConnector, error) {
		return &mockConnector{onStatus: onStatus}, nil
	})
	_ = sess.AddSlot(config.StreamSlotConfig{
		Platform: "tiktok",
		Channel:  "ttcreator",
		Volume:   1.0,
	})

	sess.HandleInboundEvent("tiktok:ttcreator", &chat.Event{
		Kind:        chat.EventKindMessage,
		Platform:    "tiktok",
		Channel:     "ttcreator",
		UserID:      "700999",
		UserName:    "neukenleven",
		DisplayName: "\uFE0F",
		Text:        "hello there",
	})

	logs := sess.LogSnapshot()
	if len(logs) != 1 {
		t.Fatalf("expected 1 log entry, got %d", len(logs))
	}
	if logs[0].DisplayName != "neukenleven" {
		t.Errorf("DisplayName = %q, want %q", logs[0].DisplayName, "neukenleven")
	}
	if got := logs[0].EffectiveDisplayName(); got != "neukenleven" {
		t.Errorf("EffectiveDisplayName() = %q, want %q", got, "neukenleven")
	}
}

func TestSessionCollisionAvoidanceReservedAndAutoBlends(t *testing.T) {
	t.Cleanup(func() {
		tts.SetAutoVoiceBlends(nil)
		tts.SetCustomVoiceBlends(nil)
	})

	cfg := config.DefaultConfig()
	cfg.Audio.EnabledModels = []string{tts.ModelSupertonic}
	cfg.Audio.DefaultVoice = "supertonic:f1"
	cfg.Audio.HashChatterVoices = true
	cfg.Audio.SmartGenderVoices = true
	cfg.Audio.AutoBlendCount = 10
	cfg.Audio.AvoidReservedChatterVoices = true
	cfg.Identity.ChatterVoices["twitch:regular"] = "supertonic:m2"

	tts.SetAutoVoiceBlends(tts.EffectiveAutoBlends(
		cfg.Audio.EffectiveEnabledModels(),
		cfg.Audio.DisabledChatterVoices,
		cfg.Audio.HashChatterVoices,
		cfg.Audio.AutoBlendCount,
	))

	// Find two handles that collide on supertonic:f1 in raw stateless hashing.
	pool := append([]string{}, DefaultSupertonicVoicePool...)
	pool = append(pool, tts.AutoVoiceIDsForModels(cfg.Audio.EffectiveEnabledModels())...)
	var colliders []string
	for i := range 400 {
		cand := fmt.Sprintf("lady_hearsay_%d", i)
		if chat.SelectSmartChatterVoice("twitch", cand, cand, pool, "supertonic:f1", true, "balanced", nil) == "supertonic:f1" {
			colliders = append(colliders, cand)
			if len(colliders) == 2 {
				break
			}
		}
	}
	if len(colliders) < 2 {
		t.Fatalf("failed to find two colliding handles for supertonic:f1")
	}

	store := config.NewMemoryStore()
	_ = store.Save(cfg)
	sess := NewSession(cfg, store)
	t.Cleanup(func() { _ = sess.Close() })
	sess.SetPlayer(&mockPlayer{})
	sess.SetEngine(&mockTTSEngine{})
	sess.SetConnectorFactory(func(platform string, onEvent func(*chat.Event), onStatus func(string, string)) (SlotConnector, error) {
		return &mockConnector{onStatus: onStatus}, nil
	})
	_ = sess.AddSlot(config.StreamSlotConfig{
		Platform: "twitch",
		Channel:  "streamer_a",
		Volume:   1.0,
	})

	sess.HandleInboundEvent("twitch:streamer_a", &chat.Event{
		Kind:        chat.EventKindMessage,
		Platform:    "twitch",
		Channel:     "streamer_a",
		UserName:    colliders[0],
		DisplayName: colliders[0],
		Text:        "first message",
	})
	sess.HandleInboundEvent("twitch:streamer_a", &chat.Event{
		Kind:        chat.EventKindMessage,
		Platform:    "twitch",
		Channel:     "streamer_a",
		UserName:    colliders[1],
		DisplayName: colliders[1],
		Text:        "second message",
	})

	logs := sess.LogSnapshot()
	if len(logs) != 2 {
		t.Fatalf("expected 2 log entries, got %d", len(logs))
	}
	v1, v2 := logs[0].VoiceID, logs[1].VoiceID
	if v1 == "supertonic:f1" || v2 == "supertonic:f1" {
		t.Fatalf("expected reserved default voice supertonic:f1 to be avoided, got (%q, %q)", v1, v2)
	}
	if v1 == v2 {
		t.Fatalf("expected colliding chatters in session to get distinct voices, both got %q", v1)
	}
}

func TestSessionTwitchEmotePrefixStripping(t *testing.T) {
	cfg := config.DefaultConfig()
	if !cfg.Audio.StripEmotePrefixes {
		t.Fatal("expected Audio.StripEmotePrefixes=true by default")
	}
	cfg.Audio.SpeakNames = true
	cfg.Audio.SpeakEmotes = true
	cfg.Audio.StripEmotePrefixes = true

	store := config.NewMemoryStore()
	_ = store.Save(cfg)
	sess := NewSession(cfg, store)
	t.Cleanup(func() { _ = sess.Close() })
	sess.SetPlayer(&mockPlayer{})
	sess.SetEngine(&mockTTSEngine{})
	sess.SetConnectorFactory(func(platform string, onEvent func(*chat.Event), onStatus func(string, string)) (SlotConnector, error) {
		return &mockConnector{onStatus: onStatus}, nil
	})
	_ = sess.AddSlot(config.StreamSlotConfig{
		Platform: "twitch",
		Channel:  "mrpoundsign",
		Volume:   1.0,
	})

	// 1. Enabled -> strips prefix (IRC mode without OwnerID)
	sess.HandleInboundEvent("twitch:mrpoundsign", &chat.Event{
		ID:          "hs-strip-on",
		Kind:        chat.EventKindMessage,
		Platform:    "twitch",
		Channel:     "mrpoundsign",
		UserName:    "alice",
		DisplayName: "Alice",
		Text:        "Nice mrpouEnhance!",
		EmoteSpans: []chat.EmoteSpan{
			{Start: 5, End: 17, ID: "e1", Name: "mrpouEnhance"},
		},
	})

	// 2. Disabled -> keeps full emote name
	if err := sess.UpdateConfig(func(c *config.Config) {
		c.Audio.StripEmotePrefixes = false
	}); err != nil {
		t.Fatalf("UpdateConfig failed: %v", err)
	}

	sess.HandleInboundEvent("twitch:mrpoundsign", &chat.Event{
		ID:          "hs-strip-off",
		Kind:        chat.EventKindMessage,
		Platform:    "twitch",
		Channel:     "mrpoundsign",
		UserName:    "bob",
		DisplayName: "Bob",
		Text:        "Nice mrpouEnhance!",
		EmoteSpans: []chat.EmoteSpan{
			{Start: 5, End: 17, ID: "e1", Name: "mrpouEnhance"},
		},
	})

	logs := sess.LogSnapshot()
	if len(logs) != 2 {
		t.Fatalf("expected 2 log entries, got %d", len(logs))
	}
	if want := "Alice: Nice Enhance!"; logs[0].SpokenText != want {
		t.Errorf("strip enabled spoken = %q, want %q", logs[0].SpokenText, want)
	}
	if logs[0].Text != "Nice mrpouEnhance!" {
		t.Errorf("expected raw event text preserved, got %q", logs[0].Text)
	}
	if want := "Bob: Nice mrpouEnhance!"; logs[1].SpokenText != want {
		t.Errorf("strip disabled spoken = %q, want %q", logs[1].SpokenText, want)
	}

	// 3. Enabled + DeduplicateEmotes=true still deduplicates cheermotes
	if err := sess.UpdateConfig(func(c *config.Config) {
		c.Audio.StripEmotePrefixes = true
		c.Audio.DeduplicateEmotes = true
	}); err != nil {
		t.Fatalf("UpdateConfig failed: %v", err)
	}
	sess.HandleInboundEvent("twitch:mrpoundsign", &chat.Event{
		ID:          "hs-cheer-dedupe",
		Kind:        chat.EventKindMessage,
		Platform:    "twitch",
		Channel:     "mrpoundsign",
		UserName:    "carol",
		DisplayName: "Carol",
		Text:        "Cheer100 Cheer100",
		EmoteSpans: []chat.EmoteSpan{
			{Start: 0, End: 8, ID: "cheermote:cheer", Name: "Cheer100", Bits: 100},
			{Start: 9, End: 17, ID: "cheermote:cheer", Name: "Cheer100", Bits: 100},
		},
	})
	logsAfterCheer := sess.LogSnapshot()
	if len(logsAfterCheer) != 3 {
		t.Fatalf("expected 3 log entries, got %d", len(logsAfterCheer))
	}
	if want := "Carol: Cheer100"; logsAfterCheer[2].SpokenText != want {
		t.Errorf("cheermote dedupe spoken = %q, want %q", logsAfterCheer[2].SpokenText, want)
	}
}

func TestSessionTranslationIgnorePhrasesPreservedWithEmotePrefixStripping(t *testing.T) {
	var apiHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		apiHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"translatedText": "thank you",
		})
	}))
	defer srv.Close()

	store := config.NewMemoryStore()
	cfg, _ := store.Load()
	cfg.Audio.SpeakNames = false
	cfg.Audio.SpeakEmotes = true
	cfg.Audio.StripEmotePrefixes = true
	cfg.Translation.Enabled = true
	cfg.Translation.Provider = "libretranslate"
	cfg.Translation.TargetLang = "ja"
	cfg.Translation.MinConfidence = 0.01
	cfg.Translation.EndpointURL = srv.URL
	cfg.Translation.IgnorePhrases = nil
	_ = store.Save(cfg)

	sess := NewSession(cfg, store)
	defer func() { _ = sess.Close() }()
	sess.translator.SetHTTPClient(srv.Client())
	sess.SetPlayer(&mockPlayer{})
	sess.SetEngine(&mockTTSEngine{})
	sess.SetConnectorFactory(func(platform string, onEvent func(*chat.Event), onStatus func(string, string)) (SlotConnector, error) {
		return &mockConnector{onStatus: onStatus}, nil
	})
	_ = sess.AddSlot(config.StreamSlotConfig{Platform: "twitch", Channel: "mrpoundsign", Volume: 1.0})

	// 1. Control case (empty IgnorePhrases, TargetLang="ja"): "@viewer2 mrpouMerci" strips to "Merci" and translates.
	ctrlMsg := "@viewer2 mrpouMerci"
	sess.HandleInboundEvent("twitch:mrpoundsign", &chat.Event{
		Kind:     chat.EventKindMessage,
		Platform: "twitch",
		Channel:  "mrpoundsign",
		UserName: "viewer0",
		Text:     ctrlMsg,
		EmoteSpans: []chat.EmoteSpan{
			{Start: strings.Index(ctrlMsg, "mrpouMerci"), End: strings.Index(ctrlMsg, "mrpouMerci") + len("mrpouMerci"), ID: "e1", Name: "mrpouMerci"},
		},
	})
	if hits := apiHits.Load(); hits != 1 {
		t.Fatalf("expected 1 translation API hit in control case, got %d", hits)
	}

	// 2. IgnorePhrases=["mrpouMerci"]: stripping to "Merci" must NOT bypass ignore rule,
	// even alongside an @mention stripped during translation probe cleanup.
	if err := sess.UpdateConfig(func(c *config.Config) {
		c.Translation.IgnorePhrases = []string{"mrpouMerci"}
	}); err != nil {
		t.Fatalf("UpdateConfig failed: %v", err)
	}
	for _, rawMsg := range []string{"mrpouMerci", "@viewer2 mrpouMerci"} {
		sess.translator.ClearCache()
		sess.HandleInboundEvent("twitch:mrpoundsign", &chat.Event{
			Kind:     chat.EventKindMessage,
			Platform: "twitch",
			Channel:  "mrpoundsign",
			UserName: "viewer1",
			Text:     rawMsg,
			EmoteSpans: []chat.EmoteSpan{
				{Start: strings.Index(rawMsg, "mrpouMerci"), End: strings.Index(rawMsg, "mrpouMerci") + len("mrpouMerci"), ID: "e1", Name: "mrpouMerci"},
			},
		})
	}
	if hits := apiHits.Load(); hits != 1 {
		t.Fatalf("expected no additional translation API hits when unstripped emote matches IgnorePhrases, got %d total", hits)
	}

	// 2b. Saved pattern matching sanitized unstripped emote + "link" ("mrpouMerci link") preserves exclusion.
	if err := sess.UpdateConfig(func(c *config.Config) {
		c.Translation.IgnorePhrases = []string{"mrpouMerci link"}
	}); err != nil {
		t.Fatalf("UpdateConfig failed: %v", err)
	}
	sess.translator.ClearCache()
	sess.HandleInboundEvent("twitch:mrpoundsign", &chat.Event{
		Kind:     chat.EventKindMessage,
		Platform: "twitch",
		Channel:  "mrpoundsign",
		UserName: "viewer1b",
		Text:     "mrpouMerci https://example.com",
		EmoteSpans: []chat.EmoteSpan{
			{Start: 0, End: len("mrpouMerci"), ID: "e1", Name: "mrpouMerci"},
		},
	})
	if hits := apiHits.Load(); hits != 1 {
		t.Fatalf("expected 0 additional API hits when sanitized unstripped text matches IgnorePhrases, got %d total", hits)
	}

	// 3. Unrelated IgnorePhrases must NOT cause raw language-detection thresholds to veto translation
	// (e.g. "gracias https://example.com" -> sanitized "gracias link", raw probe "gracias").
	if err := sess.UpdateConfig(func(c *config.Config) {
		c.Translation.TargetLang = "en"
		c.Translation.MinConfidence = 0.65
		c.Translation.IgnorePhrases = []string{"unrelated"}
	}); err != nil {
		t.Fatalf("UpdateConfig failed: %v", err)
	}
	sess.translator.ClearCache()
	sess.HandleInboundEvent("twitch:mrpoundsign", &chat.Event{
		Kind:     chat.EventKindMessage,
		Platform: "twitch",
		Channel:  "mrpoundsign",
		UserName: "viewer2",
		Text:     "gracias https://example.com",
	})
	if hits := apiHits.Load(); hits != 2 {
		t.Fatalf("expected translation API hit for non-ignored URL message, got %d total", hits)
	}
}
