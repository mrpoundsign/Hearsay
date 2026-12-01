package ui

import (
	"image/color"
	"math"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// insetLayout adds explicit per-side padding around a single child object.
type insetLayout struct {
	top, right, bottom, left float32
}

func (l *insetLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	if len(objects) == 0 {
		return
	}
	w := max(0, size.Width-l.left-l.right)
	h := max(0, size.Height-l.top-l.bottom)
	for _, obj := range objects {
		if !obj.Visible() {
			continue
		}
		obj.Move(fyne.NewPos(l.left, l.top))
		obj.Resize(fyne.NewSize(w, h))
	}
}

func (l *insetLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	var minW, minH float32
	for _, obj := range objects {
		if !obj.Visible() {
			continue
		}
		ms := obj.MinSize()
		minW = max(minW, ms.Width)
		minH = max(minH, ms.Height)
	}
	return fyne.NewSize(minW+l.left+l.right, minH+l.top+l.bottom)
}

func insetPad(top, right, bottom, left float32, obj fyne.CanvasObject) fyne.CanvasObject {
	return container.New(&insetLayout{top: top, right: right, bottom: bottom, left: left}, obj)
}

// weightedTwoColLayout arranges two items horizontally according to leftWeight (0..1) and gap.
type weightedTwoColLayout struct {
	leftWeight float32
	gap        float32
}

func (l *weightedTwoColLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	if len(objects) < 2 {
		if len(objects) == 1 {
			objects[0].Move(fyne.NewPos(0, 0))
			objects[0].Resize(size)
		}
		return
	}
	avail := max(0, size.Width-l.gap)
	leftMin := objects[0].MinSize().Width
	rightMin := objects[1].MinSize().Width
	leftW := avail * l.leftWeight
	if leftW < leftMin && avail-leftMin >= rightMin {
		leftW = leftMin
	}
	if avail-leftW < rightMin && leftW > leftMin {
		leftW = max(leftMin, avail-rightMin)
	}
	rightW := max(0, avail-leftW)
	objects[0].Move(fyne.NewPos(0, 0))
	objects[0].Resize(fyne.NewSize(leftW, size.Height))
	objects[1].Move(fyne.NewPos(leftW+l.gap, 0))
	objects[1].Resize(fyne.NewSize(rightW, size.Height))
}

func (l *weightedTwoColLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	if len(objects) == 0 {
		return fyne.NewSize(0, 0)
	}
	if len(objects) == 1 {
		return objects[0].MinSize()
	}
	m0 := objects[0].MinSize()
	m1 := objects[1].MinSize()
	return fyne.NewSize(m0.Width+l.gap+m1.Width, max(m0.Height, m1.Height))
}

func newWeightedTwoCol(leftWeight, gap float32, left, right fyne.CanvasObject) fyne.CanvasObject {
	return container.New(&weightedTwoColLayout{leftWeight: leftWeight, gap: gap}, left, right)
}

// surfaceCardWidget renders a rounded themed surface card with automatic dark / high-contrast updates.
type surfaceCardWidget struct {
	widget.BaseWidget
	bg      *canvas.Rectangle
	body    fyne.CanvasObject
	compact bool
}

func newSurfaceCard(content fyne.CanvasObject, _ bool) fyne.CanvasObject {
	return newThemedCard(content, false)
}

func newCompactSurfaceCard(content fyne.CanvasObject, _ bool) fyne.CanvasObject {
	return newThemedCard(content, true)
}

func newThemedCard(content fyne.CanvasObject, compact bool) *surfaceCardWidget {
	bg := canvas.NewRectangle(theme.Color(theme.ColorNameOverlayBackground))
	bg.CornerRadius = 8
	bg.StrokeColor = theme.Color(theme.ColorNameSeparator)
	bg.StrokeWidth = 1
	pad := insetPad(8, 10, 8, 10, content)
	if compact {
		pad = insetPad(6, 10, 6, 10, content)
	}
	w := &surfaceCardWidget{
		bg:      bg,
		body:    container.NewStack(bg, pad),
		compact: compact,
	}
	w.ExtendBaseWidget(w)
	return w
}

func (w *surfaceCardWidget) CreateRenderer() fyne.WidgetRenderer {
	w.syncColors()
	return &surfaceCardRenderer{w: w, inner: widget.NewSimpleRenderer(w.body)}
}

func (w *surfaceCardWidget) syncColors() {
	w.bg.FillColor = theme.Color(theme.ColorNameOverlayBackground)
	w.bg.StrokeColor = theme.Color(theme.ColorNameSeparator)
	w.bg.Refresh()
}

type surfaceCardRenderer struct {
	w     *surfaceCardWidget
	inner fyne.WidgetRenderer
}

func (r *surfaceCardRenderer) Destroy()                     { r.inner.Destroy() }
func (r *surfaceCardRenderer) Layout(s fyne.Size)           { r.inner.Layout(s) }
func (r *surfaceCardRenderer) MinSize() fyne.Size           { return r.inner.MinSize() }
func (r *surfaceCardRenderer) Objects() []fyne.CanvasObject { return r.inner.Objects() }
func (r *surfaceCardRenderer) Refresh() {
	r.w.syncColors()
	r.inner.Refresh()
}

func newMinWidth(width float32, obj fyne.CanvasObject) fyne.CanvasObject {
	return container.New(&minWidthLayout{minW: width}, obj)
}

type minWidthLayout struct {
	minW float32
}

func (l *minWidthLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	for _, obj := range objects {
		if !obj.Visible() {
			continue
		}
		obj.Move(fyne.NewPos(0, 0))
		obj.Resize(size)
	}
}

func (l *minWidthLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	var w, h float32
	for _, obj := range objects {
		if !obj.Visible() {
			continue
		}
		ms := obj.MinSize()
		w = max(w, ms.Width)
		h = max(h, ms.Height)
	}
	return fyne.NewSize(max(l.minW, w), h)
}

type tightVBoxLayout struct {
	gap float32
}

func newTightVBox(gap float32, objs ...fyne.CanvasObject) *fyne.Container {
	return container.New(&tightVBoxLayout{gap: gap}, objs...)
}

func (l *tightVBoxLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	y := float32(0)
	first := true
	for _, obj := range objects {
		if !obj.Visible() {
			continue
		}
		if !first {
			y += l.gap
		}
		first = false
		h := obj.MinSize().Height
		obj.Move(fyne.NewPos(0, y))
		obj.Resize(fyne.NewSize(size.Width, h))
		y += h
	}
}

func (l *tightVBoxLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	var w, h float32
	first := true
	for _, obj := range objects {
		if !obj.Visible() {
			continue
		}
		if !first {
			h += l.gap
		}
		first = false
		ms := obj.MinSize()
		w = max(w, ms.Width)
		h += ms.Height
	}
	return fyne.NewSize(w, h)
}

type topAndFillLayout struct {
	gap float32
}

func newTopAndFill(gap float32, top, fill fyne.CanvasObject) *fyne.Container {
	return container.New(&topAndFillLayout{gap: gap}, top, fill)
}

func (l *topAndFillLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	if len(objects) == 0 {
		return
	}
	if len(objects) == 1 {
		objects[0].Move(fyne.NewPos(0, 0))
		objects[0].Resize(size)
		return
	}
	topH := objects[0].MinSize().Height
	objects[0].Move(fyne.NewPos(0, 0))
	objects[0].Resize(fyne.NewSize(size.Width, topH))
	y := topH + l.gap
	objects[1].Move(fyne.NewPos(0, y))
	objects[1].Resize(fyne.NewSize(size.Width, max(0, size.Height-y)))
}

func (l *topAndFillLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	if len(objects) == 0 {
		return fyne.NewSize(0, 0)
	}
	if len(objects) == 1 {
		return objects[0].MinSize()
	}
	m0 := objects[0].MinSize()
	m1 := objects[1].MinSize()
	return fyne.NewSize(max(m0.Width, m1.Width), m0.Height+l.gap+m1.Height)
}

// widthAwareBox wraps a child object and invokes onMetrics whenever its allocated width or theme text size changes.
type widthAwareBox struct {
	widget.BaseWidget
	child        fyne.CanvasObject
	onMetrics    func(width float32)
	lastWidth    float32
	lastTextSize float32
}

func newWidthAwareBox(child fyne.CanvasObject, onMetrics func(width float32)) *widthAwareBox {
	w := &widthAwareBox{
		child:     child,
		onMetrics: onMetrics,
	}
	w.ExtendBaseWidget(w)
	return w
}

func (w *widthAwareBox) CreateRenderer() fyne.WidgetRenderer {
	return &widthAwareBoxRenderer{w: w}
}

type widthAwareBoxRenderer struct {
	w *widthAwareBox
}

func (r *widthAwareBoxRenderer) Destroy() {}

func (r *widthAwareBoxRenderer) Layout(size fyne.Size) {
	r.w.child.Move(fyne.NewPos(0, 0))
	r.w.child.Resize(size)
	curText := theme.TextSize()
	if size.Width > 0 && (math.Abs(float64(size.Width-r.w.lastWidth)) > 1.0 || math.Abs(float64(curText-r.w.lastTextSize)) > 0.1) {
		r.w.lastWidth = size.Width
		r.w.lastTextSize = curText
		if r.w.onMetrics != nil {
			r.w.onMetrics(size.Width)
		}
	}
}

func (r *widthAwareBoxRenderer) MinSize() fyne.Size {
	return r.w.child.MinSize()
}

func (r *widthAwareBoxRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.w.child}
}

func (r *widthAwareBoxRenderer) Refresh() {
	curText := theme.TextSize()
	if r.w.lastWidth > 0 && math.Abs(float64(curText-r.w.lastTextSize)) > 0.1 {
		r.w.lastTextSize = curText
		if r.w.onMetrics != nil {
			r.w.onMetrics(r.w.lastWidth)
		}
	}
	r.w.child.Refresh()
}

func newPillBadge(label string, bg, fg color.Color) fyne.CanvasObject {
	rect := canvas.NewRectangle(bg)
	rect.CornerRadius = 5
	txt := canvas.NewText(label, fg)
	txt.TextStyle = fyne.TextStyle{Bold: true}
	txt.TextSize = max(11, theme.TextSize()*0.78)
	txt.Alignment = fyne.TextAlignCenter
	return container.NewStack(rect, insetPad(2, 7, 2, 7, container.NewCenter(txt)))
}

// pillBadgeWidget is a reusable, dynamically updatable rounded badge for widget.List rows and pack cards.
type pillBadgeWidget struct {
	widget.BaseWidget
	box  *fyne.Container
	pill *fyne.Container
	bg   *canvas.Rectangle
	txt  *canvas.Text
	dotW *fyne.Container
	dot  *canvas.Circle
}

func newPillBadgeWidget() *pillBadgeWidget {
	bg := canvas.NewRectangle(color.NRGBA{R: 0x33, G: 0x41, B: 0x55, A: 0xFF})
	bg.CornerRadius = 5
	txt := canvas.NewText("", color.NRGBA{R: 0xF8, G: 0xFA, B: 0xFC, A: 0xFF})
	txt.TextStyle = fyne.TextStyle{Bold: true}
	txt.TextSize = max(11, theme.TextSize()*0.76)
	txt.Alignment = fyne.TextAlignCenter
	pill := container.NewStack(bg, insetPad(2, 6, 2, 6, container.NewCenter(txt)))

	dot := canvas.NewCircle(color.NRGBA{R: 0x34, G: 0xD3, B: 0x99, A: 0xFF})
	dotWrap := container.NewCenter(container.NewGridWrap(fyne.NewSize(8, 8), dot))
	dotWrap.Hide()

	p := &pillBadgeWidget{
		box:  container.NewStack(pill, dotWrap),
		pill: pill,
		bg:   bg,
		txt:  txt,
		dotW: dotWrap,
		dot:  dot,
	}
	p.ExtendBaseWidget(p)
	return p
}

func (p *pillBadgeWidget) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(p.box)
}

func (p *pillBadgeWidget) SetDot(col color.Color) {
	p.pill.Hide()
	p.dot.FillColor = col
	p.dot.Refresh()
	p.dotW.Show()
	p.box.Refresh()
	p.Refresh()
}

func (p *pillBadgeWidget) SetPill(label string, bg, fg color.Color) {
	p.dotW.Hide()
	p.bg.FillColor = bg
	p.bg.Refresh()
	p.txt.Text = label
	p.txt.Color = fg
	p.txt.TextSize = max(11, theme.TextSize()*0.76)
	p.txt.Refresh()
	p.pill.Show()
	p.pill.Refresh()
	p.box.Refresh()
	p.Refresh()
}

func platformAccentColor(platform string) color.Color {
	switch strings.ToLower(strings.TrimSpace(platform)) {
	case "twitch":
		return color.NRGBA{R: 0x91, G: 0x46, B: 0xFF, A: 0xFF}
	case "youtube":
		return color.NRGBA{R: 0xFF, G: 0x33, B: 0x33, A: 0xFF}
	case "kick":
		return color.NRGBA{R: 0x53, G: 0xFC, B: 0x18, A: 0xFF}
	case "tiktok":
		return color.NRGBA{R: 0x25, G: 0xF4, B: 0xEE, A: 0xFF}
	default:
		return color.NRGBA{R: 0x34, G: 0xD3, B: 0x99, A: 0xFF}
	}
}

func newStatusDot(col color.Color, size float32) fyne.CanvasObject {
	dot := canvas.NewCircle(col)
	return container.NewCenter(container.NewGridWrap(fyne.NewSize(size, size), dot))
}

func newSubtleLabel(text string) *widget.Label {
	lbl := widget.NewLabel(text)
	lbl.Wrapping = fyne.TextWrapWord
	return lbl
}

func newHSpacer(width float32) fyne.CanvasObject {
	sp := canvas.NewRectangle(color.Transparent)
	sp.SetMinSize(fyne.NewSize(width, 1))
	return sp
}

func newRemovableChip(icon fyne.Resource, badgeText string, label string, onRemove func()) (*fyne.Container, *widget.Button) {
	bg := canvas.NewRectangle(theme.Color(theme.ColorNameInputBackground))
	bg.CornerRadius = 6
	bg.StrokeColor = theme.Color(theme.ColorNameSeparator)
	bg.StrokeWidth = 1

	var leading fyne.CanvasObject
	switch {
	case icon != nil:
		img := canvas.NewImageFromResource(icon)
		img.FillMode = canvas.ImageFillContain
		img.SetMinSize(fyne.NewSize(16, 16))
		leading = newMinWidth(28, container.NewCenter(img))
	case badgeText != "":
		leading = newMinWidth(28, container.NewCenter(newPillBadge(
			badgeText,
			color.NRGBA{R: 0x33, G: 0x41, B: 0x55, A: 0xFF},
			color.NRGBA{R: 0xE2, G: 0xE8, B: 0xF0, A: 0xFF},
		)))
	}

	lbl := widget.NewLabel(label)
	lbl.Truncation = fyne.TextTruncateEllipsis

	rmBtn := widget.NewButtonWithIcon("", theme.CancelIcon(), onRemove)
	rmBtn.Importance = widget.LowImportance

	inner := container.NewBorder(nil, nil, leading, rmBtn, lbl)
	chip := container.NewStack(bg, insetPad(1, 4, 1, 8, inner))
	return chip, rmBtn
}

func newCompactTagChip(label string, onRemove func()) (*fyne.Container, *widget.Button) {
	bg := canvas.NewRectangle(theme.Color(theme.ColorNameInputBackground))
	bg.CornerRadius = 6
	bg.StrokeColor = theme.Color(theme.ColorNameSeparator)
	bg.StrokeWidth = 1

	lbl := widget.NewLabelWithStyle(label, fyne.TextAlignCenter, fyne.TextStyle{Bold: true})
	rmBtn := widget.NewButtonWithIcon("", theme.CancelIcon(), onRemove)
	rmBtn.Importance = widget.LowImportance

	chip := container.NewStack(bg, insetPad(1, 2, 1, 8, container.NewHBox(lbl, rmBtn)))
	return chip, rmBtn
}

// ensureReadableOnDark lifts low-luminance chatter colors toward white while preserving hue
// so colored usernames remain legible on Obsidian Slate (#0F172A) and pure-black High Contrast.
func ensureReadableOnDark(c color.Color, highContrast bool) color.Color {
	nrgba := color.NRGBAModel.Convert(c).(color.NRGBA)
	r := float64(nrgba.R) / 255.0
	g := float64(nrgba.G) / 255.0
	b := float64(nrgba.B) / 255.0

	lum := relativeLuminance(r, g, b)
	targetLum := 0.34
	if highContrast {
		targetLum = 0.45
	}
	if lum >= targetLum {
		return nrgba
	}

	// Binary search minimal blend factor toward white that reaches targetLum.
	lo, hi := 0.0, 1.0
	for range 12 {
		mid := (lo + hi) * 0.5
		mr := r + (1.0-r)*mid
		mg := g + (1.0-g)*mid
		mb := b + (1.0-b)*mid
		if relativeLuminance(mr, mg, mb) >= targetLum {
			hi = mid
		} else {
			lo = mid
		}
	}
	t := hi
	return color.NRGBA{
		R: uint8(math.Round((r + (1.0-r)*t) * 255.0)),
		G: uint8(math.Round((g + (1.0-g)*t) * 255.0)),
		B: uint8(math.Round((b + (1.0-b)*t) * 255.0)),
		A: 0xFF,
	}
}

func linearizeChannel(v float64) float64 {
	if v <= 0.03928 {
		return v / 12.92
	}
	return math.Pow((v+0.055)/1.055, 2.4)
}

func relativeLuminance(r, g, b float64) float64 {
	return 0.2126*linearizeChannel(r) + 0.7152*linearizeChannel(g) + 0.0722*linearizeChannel(b)
}
