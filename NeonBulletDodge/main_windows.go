//go:build windows

package main

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const (
	appTitle  = "네온 코어: 스테이지 생존 v2.1.2"
	className = "NeonBulletDodgeStageWindow"

	wmCreate      = 0x0001
	wmDestroy     = 0x0002
	wmSize        = 0x0005
	wmPaint       = 0x000F
	wmClose       = 0x0010
	wmEraseBkgnd  = 0x0014
	wmSysCommand  = 0x0112
	wmTimer       = 0x0113
	wmKeyDown     = 0x0100
	wmKeyUp       = 0x0101
	wmActivateApp = 0x001C

	scMaximize = 0xF030

	vkLeft   = 0x25
	vkUp     = 0x26
	vkRight  = 0x27
	vkDown   = 0x28
	vkReturn = 0x0D
	vkEscape = 0x1B
	vkSpace  = 0x20
	vkShift  = 0x10
	vkA      = 0x41
	vkD      = 0x44
	vkE      = 0x45
	vkM      = 0x4D
	vkP      = 0x50
	vkR      = 0x52
	vkS      = 0x53
	vkW      = 0x57

	wsCaption        = 0x00C00000
	wsSysMenu        = 0x00080000
	wsMinimizeBox    = 0x00020000
	wsVisible        = 0x10000000
	fixedWindowStyle = wsCaption | wsSysMenu | wsMinimizeBox

	swShow      = 5
	idcArrow    = 32512
	colorWindow = 5

	dtCenter     = 0x00000001
	dtVCenter    = 0x00000004
	dtSingleLine = 0x00000020
	dtWordBreak  = 0x00000010
	dtLeft       = 0x00000000
	transparent  = 1

	stateMenu = iota
	statePlaying
	statePaused
	stateGameOver
	stateClear

	warningLine = iota
	warningCircle
	warningRect

	attackSingle = iota
	attackFan
	attackRing
	attackWall
	attackLaser
	attackBloom

	timerIntervalMs          = 8
	fixedClientW             = 960
	fixedClientH             = 640
	fixedStep                = 1.0 / 120.0
	arenaMargin              = 28.0
	defaultDuration          = 300.0
	baseDifficultyMultiplier = 1.5
)

type point struct{ X, Y int32 }
type rect struct{ Left, Top, Right, Bottom int32 }
type msg struct {
	Hwnd     uintptr
	Message  uint32
	WParam   uintptr
	LParam   uintptr
	Time     uint32
	Pt       point
	LPrivate uint32
}
type paintStruct struct {
	Hdc         uintptr
	FErase      int32
	RcPaint     rect
	FRestore    int32
	FIncUpdate  int32
	RgbReserved [32]byte
}
type wndClassEx struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type StageRecord struct {
	BestScore int     `json:"bestScore"`
	BestTime  float64 `json:"bestTime"`
	Clears    int     `json:"clears"`
}

type SaveData struct {
	BestScore  int                    `json:"bestScore"`
	BestWave   int                    `json:"bestWave"`
	BestTime   float64                `json:"bestTime"`
	TotalRuns  int                    `json:"totalRuns"`
	TotalGraze int                    `json:"totalGraze"`
	Records    map[string]StageRecord `json:"records,omitempty"`
}

type StageTheme struct {
	Background    string   `json:"background"`
	BackgroundAlt string   `json:"backgroundAlt"`
	Grid          string   `json:"grid"`
	Accent        string   `json:"accent"`
	Danger        string   `json:"danger"`
	BulletPalette []string `json:"bulletPalette"`
}

type PatternEntry struct {
	Type   string `json:"type"`
	Weight int    `json:"weight"`
}

type StagePhase struct {
	At        float64        `json:"at"`
	Name      string         `json:"name"`
	Intensity float64        `json:"intensity"`
	Patterns  []PatternEntry `json:"patterns"`
}

type StagePackage struct {
	SchemaVersion   int          `json:"schemaVersion"`
	ID              string       `json:"id"`
	Name            string       `json:"name"`
	Subtitle        string       `json:"subtitle"`
	Description     string       `json:"description"`
	Difficulty      string       `json:"difficulty"`
	Order           int          `json:"order"`
	DurationSeconds float64      `json:"durationSeconds"`
	Theme           StageTheme   `json:"theme"`
	Phases          []StagePhase `json:"phases"`
	SourcePath      string       `json:"-"`
}

type Bullet struct {
	X, Y   float64
	VX, VY float64
	Radius float64
	Kind   int
	Life   float64
	Grazed bool
}

type Particle struct {
	X, Y   float64
	VX, VY float64
	Life   float64
	Size   float64
	Kind   int
}

type Warning struct {
	Shape          int
	X1, Y1, X2, Y2 float64
	Radius         float64
	Life           float64
	Total          float64
	Kind           int
}

type Laser struct {
	X1, Y1, X2, Y2 float64
	ActiveLeft     float64
	ActiveTotal    float64
	Width          float64
	Kind           int
}

type PendingAttack struct {
	AttackType      int
	Delay           float64
	X, Y            float64
	X2, Y2          float64
	VX, VY          float64
	Angle           float64
	Spread          float64
	Speed           float64
	Radius          float64
	Count           int
	Kind            int
	Side            int
	Gap             float64
	Width           float64
	ActiveTime      float64
	AlternateSpeeds bool
}

type Game struct {
	State              int
	Width              int
	Height             int
	SelectedStage      int
	StageIndex         int
	PhaseIndex         int
	PhaseName          string
	PlayerX, PlayerY   float64
	PlayerVX, PlayerVY float64
	PlayerR            float64
	PlayerAngle        float64
	PlayerTargetAngle  float64
	HP                 int
	MaxHP              int
	Invuln             float64
	DashTime           float64
	DashCooldown       float64
	DashDirX, DashDirY float64
	Pulse              int
	PulseFlash         float64
	StageTime          float64
	Score              float64
	Combo              int
	ComboTimer         float64
	Graze              int
	PatternClock       float64
	PatternRemaining   float64
	ShotClock          float64
	PatternType        string
	Intensity          float64
	Shake              float64
	Bullets            []Bullet
	Particles          []Particle
	Warnings           []Warning
	Lasers             []Laser
	Pending            []PendingAttack
	Keys               map[uintptr]bool
	LastTick           time.Time
	Accumulator        float64
	PausedByFocus      bool
	NewRecord          bool
}

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	winmm    = syscall.NewLazyDLL("winmm.dll")

	procRegisterClassExW   = user32.NewProc("RegisterClassExW")
	procCreateWindowExW    = user32.NewProc("CreateWindowExW")
	procDefWindowProcW     = user32.NewProc("DefWindowProcW")
	procShowWindow         = user32.NewProc("ShowWindow")
	procUpdateWindow       = user32.NewProc("UpdateWindow")
	procGetMessageW        = user32.NewProc("GetMessageW")
	procTranslateMessage   = user32.NewProc("TranslateMessage")
	procDispatchMessageW   = user32.NewProc("DispatchMessageW")
	procPostQuitMessage    = user32.NewProc("PostQuitMessage")
	procBeginPaint         = user32.NewProc("BeginPaint")
	procEndPaint           = user32.NewProc("EndPaint")
	procGetClientRect      = user32.NewProc("GetClientRect")
	procInvalidateRect     = user32.NewProc("InvalidateRect")
	procSetTimer           = user32.NewProc("SetTimer")
	procKillTimer          = user32.NewProc("KillTimer")
	procLoadCursorW        = user32.NewProc("LoadCursorW")
	procSetProcessDPIAware = user32.NewProc("SetProcessDPIAware")
	procAdjustWindowRect   = user32.NewProc("AdjustWindowRect")
	procGetSystemMetrics   = user32.NewProc("GetSystemMetrics")

	procGetModuleHandleW = kernel32.NewProc("GetModuleHandleW")
	procTimeBeginPeriod  = winmm.NewProc("timeBeginPeriod")
	procTimeEndPeriod    = winmm.NewProc("timeEndPeriod")

	procCreateCompatibleDC     = gdi32.NewProc("CreateCompatibleDC")
	procCreateCompatibleBitmap = gdi32.NewProc("CreateCompatibleBitmap")
	procSelectObject           = gdi32.NewProc("SelectObject")
	procDeleteObject           = gdi32.NewProc("DeleteObject")
	procDeleteDC               = gdi32.NewProc("DeleteDC")
	procBitBlt                 = gdi32.NewProc("BitBlt")
	procCreateSolidBrush       = gdi32.NewProc("CreateSolidBrush")
	procFillRect               = user32.NewProc("FillRect")
	procCreatePen              = gdi32.NewProc("CreatePen")
	procMoveToEx               = gdi32.NewProc("MoveToEx")
	procLineTo                 = gdi32.NewProc("LineTo")
	procEllipse                = gdi32.NewProc("Ellipse")
	procPolygon                = gdi32.NewProc("Polygon")
	procRectangle              = gdi32.NewProc("Rectangle")
	procRoundRect              = gdi32.NewProc("RoundRect")
	procSetBkMode              = gdi32.NewProc("SetBkMode")
	procSetTextColor           = gdi32.NewProc("SetTextColor")
	procDrawTextW              = user32.NewProc("DrawTextW")
	procCreateFontW            = gdi32.NewProc("CreateFontW")
	procGetStockObject         = gdi32.NewProc("GetStockObject")

	hwnd         uintptr
	memDC        uintptr
	memBitmap    uintptr
	memOldBitmap uintptr
	bufferW      int
	bufferH      int

	fontTitle  uintptr
	fontLarge  uintptr
	fontMedium uintptr
	fontSmall  uintptr
	fontTiny   uintptr

	brushCache = map[uint32]uintptr{}
	penCache   = map[uint64]uintptr{}
	game       Game
	save       SaveData
	savePath   string
	stagesDir  string
	stages     []StagePackage
	rng        = rand.New(rand.NewSource(time.Now().UnixNano()))
)

var validPatterns = map[string]bool{
	"rain": true, "aimed_fan": true, "side_stream": true, "laser": true,
	"ring": true, "wall": true, "spiral": true, "cross": true,
	"boss_spiral": true, "sniper": true, "boss_wall": true, "bloom": true,
}

func main() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	procSetProcessDPIAware.Call()
	procTimeBeginPeriod.Call(1)
	defer procTimeEndPeriod.Call(1)
	setupPaths()
	loadSave()
	loadStages()
	initGame()

	instance, _, _ := procGetModuleHandleW.Call(0)
	classNamePtr, _ := syscall.UTF16PtrFromString(className)
	titlePtr, _ := syscall.UTF16PtrFromString(appTitle)
	cursor, _, _ := procLoadCursorW.Call(0, idcArrow)
	wc := wndClassEx{
		CbSize:        uint32(unsafe.Sizeof(wndClassEx{})),
		Style:         0x0003,
		LpfnWndProc:   syscall.NewCallback(wndProc),
		HInstance:     instance,
		HCursor:       cursor,
		HbrBackground: colorWindow + 1,
		LpszClassName: classNamePtr,
	}
	if r, _, _ := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		return
	}

	target := rect{0, 0, fixedClientW, fixedClientH}
	procAdjustWindowRect.Call(uintptr(unsafe.Pointer(&target)), fixedWindowStyle, 0)
	winW := int(target.Right - target.Left)
	winH := int(target.Bottom - target.Top)
	screenW, _, _ := procGetSystemMetrics.Call(0)
	screenH, _, _ := procGetSystemMetrics.Call(1)
	x := (int(screenW) - winW) / 2
	y := (int(screenH) - winH) / 2

	hwnd, _, _ = procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(classNamePtr)),
		uintptr(unsafe.Pointer(titlePtr)),
		fixedWindowStyle|wsVisible,
		uintptr(x), uintptr(y), uintptr(winW), uintptr(winH),
		0, 0, instance, 0,
	)
	if hwnd == 0 {
		return
	}
	procShowWindow.Call(hwnd, swShow)
	procUpdateWindow.Call(hwnd)

	var m msg
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func wndProc(h uintptr, m uint32, w, l uintptr) uintptr {
	switch m {
	case wmCreate:
		hwnd = h
		createFonts()
		game.LastTick = time.Now()
		procSetTimer.Call(h, 1, timerIntervalMs, 0)
		return 0
	case wmSysCommand:
		if w&0xFFF0 == scMaximize {
			return 0
		}
	case wmSize:
		var r rect
		procGetClientRect.Call(h, uintptr(unsafe.Pointer(&r)))
		game.Width = int(r.Right - r.Left)
		game.Height = int(r.Bottom - r.Top)
		resizeBackBuffer(game.Width, game.Height)
		clampPlayer()
		requestPaint()
		return 0
	case wmTimer:
		now := time.Now()
		dt := now.Sub(game.LastTick).Seconds()
		game.LastTick = now
		if dt > 0.08 {
			dt = 0.08
		}
		if game.State == statePlaying {
			game.Accumulator += dt
			steps := 0
			for game.Accumulator >= fixedStep && steps < 10 && game.State == statePlaying {
				update(fixedStep)
				game.Accumulator -= fixedStep
				steps++
			}
			if steps == 10 || game.State != statePlaying {
				game.Accumulator = 0
			}
		}
		requestPaint()
		return 0
	case wmKeyDown:
		if (l & (1 << 30)) == 0 {
			handleKeyPress(w)
		}
		game.Keys[w] = true
		return 0
	case wmKeyUp:
		game.Keys[w] = false
		return 0
	case wmActivateApp:
		active := w != 0
		if !active && game.State == statePlaying {
			game.State = statePaused
			game.PausedByFocus = true
			clearKeys()
		}
		return 0
	case wmPaint:
		var ps paintStruct
		dc, _, _ := procBeginPaint.Call(h, uintptr(unsafe.Pointer(&ps)))
		drawFrame(dc)
		procEndPaint.Call(h, uintptr(unsafe.Pointer(&ps)))
		return 0
	case wmEraseBkgnd:
		return 1
	case wmClose:
		saveNow()
		procDefWindowProcW.Call(h, uintptr(m), w, l)
		return 0
	case wmDestroy:
		procKillTimer.Call(h, 1)
		cleanupGDI()
		procPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(h, uintptr(m), w, l)
	return r
}

func initGame() {
	game = Game{
		State: stateMenu, Width: fixedClientW, Height: fixedClientH,
		Keys: map[uintptr]bool{}, PlayerR: 9, MaxHP: 3, Pulse: 1,
	}
	resetRun()
	game.State = stateMenu
}

func currentStage() *StagePackage {
	if len(stages) == 0 {
		return nil
	}
	idx := game.StageIndex
	if game.State == stateMenu {
		idx = game.SelectedStage
	}
	if idx < 0 || idx >= len(stages) {
		idx = 0
	}
	return &stages[idx]
}

func resetRun() {
	game.PlayerX = float64(maxInt(game.Width, fixedClientW)) * 0.5
	game.PlayerY = float64(maxInt(game.Height, fixedClientH)) * 0.78
	game.PlayerVX, game.PlayerVY = 0, 0
	game.PlayerAngle = -math.Pi / 2
	game.PlayerTargetAngle = game.PlayerAngle
	game.HP = game.MaxHP
	game.Invuln = 0
	game.DashTime = 0
	game.DashCooldown = 0
	game.Pulse = 1
	game.PulseFlash = 0
	game.StageTime = 0
	game.Score = 0
	game.Combo = 0
	game.ComboTimer = 0
	game.Graze = 0
	game.PatternClock = 0.6
	game.PatternRemaining = 0
	game.ShotClock = 0
	game.PatternType = ""
	game.Intensity = baseDifficultyMultiplier
	game.PhaseIndex = 0
	game.PhaseName = "진입"
	game.Shake = 0
	game.Bullets = game.Bullets[:0]
	game.Particles = game.Particles[:0]
	game.Warnings = game.Warnings[:0]
	game.Lasers = game.Lasers[:0]
	game.Pending = game.Pending[:0]
	game.Accumulator = 0
	game.NewRecord = false
	clearKeys()
}

func startRun() {
	if len(stages) == 0 {
		return
	}
	game.StageIndex = clampInt(game.SelectedStage, 0, len(stages)-1)
	resetRun()
	game.State = statePlaying
	save.TotalRuns++
	saveAsync()
}

func returnToMenu() {
	game.State = stateMenu
	game.SelectedStage = clampInt(game.StageIndex, 0, maxInt(0, len(stages)-1))
	clearKeys()
}

func handleKeyPress(key uintptr) {
	switch game.State {
	case stateMenu:
		switch key {
		case vkLeft, vkUp, vkA, vkW:
			if len(stages) > 0 {
				game.SelectedStage = (game.SelectedStage - 1 + len(stages)) % len(stages)
			}
		case vkRight, vkDown, vkD, vkS:
			if len(stages) > 0 {
				game.SelectedStage = (game.SelectedStage + 1) % len(stages)
			}
		case vkReturn, vkSpace:
			startRun()
		}
	case statePlaying:
		switch key {
		case vkEscape, vkP:
			game.State = statePaused
			game.PausedByFocus = false
			clearKeys()
		case vkShift:
			tryDash()
		case vkE:
			usePulse()
		}
	case statePaused:
		switch key {
		case vkM:
			returnToMenu()
		case vkEscape, vkP, vkReturn, vkSpace:
			game.State = statePlaying
			game.PausedByFocus = false
			game.LastTick = time.Now()
			game.Accumulator = 0
		}
	case stateGameOver, stateClear:
		switch key {
		case vkM, vkEscape:
			returnToMenu()
		case vkR, vkReturn, vkSpace:
			startRun()
		}
	}
}

func update(dt float64) {
	stage := currentStage()
	if stage == nil {
		return
	}
	game.StageTime += dt
	game.Score += dt * (26 + game.Intensity*5)
	if game.StageTime >= stage.DurationSeconds {
		completeRun()
		return
	}
	if game.Invuln > 0 {
		game.Invuln -= dt
	}
	if game.DashTime > 0 {
		game.DashTime -= dt
	}
	if game.DashCooldown > 0 {
		game.DashCooldown -= dt
	}
	if game.PulseFlash > 0 {
		game.PulseFlash -= dt
	}
	if game.ComboTimer > 0 {
		game.ComboTimer -= dt
		if game.ComboTimer <= 0 {
			game.Combo = 0
		}
	}
	if game.Shake > 0 {
		game.Shake -= dt
	}

	updatePlayer(dt)
	updateDirector(dt, stage)
	updatePending(dt)
	updateWarnings(dt)
	updateLasers(dt)
	updateBullets(dt)
	updateParticles(dt)
}

func updatePlayer(dt float64) {
	var dx, dy float64
	if game.Keys[vkA] || game.Keys[vkLeft] {
		dx--
	}
	if game.Keys[vkD] || game.Keys[vkRight] {
		dx++
	}
	if game.Keys[vkW] || game.Keys[vkUp] {
		dy--
	}
	if game.Keys[vkS] || game.Keys[vkDown] {
		dy++
	}
	if dx != 0 || dy != 0 {
		n := math.Hypot(dx, dy)
		dx, dy = dx/n, dy/n
		game.PlayerTargetAngle = math.Atan2(dy, dx)
	}
	speed := 260.0
	if game.Keys[vkSpace] {
		speed = 145
	}
	if game.DashTime > 0 {
		game.PlayerVX = game.DashDirX * 720
		game.PlayerVY = game.DashDirY * 720
	} else {
		targetVX, targetVY := dx*speed, dy*speed
		smooth := 1 - math.Exp(-19*dt)
		game.PlayerVX += (targetVX - game.PlayerVX) * smooth
		game.PlayerVY += (targetVY - game.PlayerVY) * smooth
	}
	angleSmooth := 1 - math.Exp(-16*dt)
	game.PlayerAngle = lerpAngle(game.PlayerAngle, game.PlayerTargetAngle, angleSmooth)
	game.PlayerX += game.PlayerVX * dt
	game.PlayerY += game.PlayerVY * dt
	clampPlayer()

	if rng.Float64() < dt*18 {
		// 기체가 실제로 바라보는 방향을 기준으로 후방 추진 파티클을 만든다.
		// PlayerAngle은 렌더링에 사용되는 회전값이므로 방향 전환 중에도 꼬리가 자연스럽게 따라간다.
		forwardX, forwardY := math.Cos(game.PlayerAngle), math.Sin(game.PlayerAngle)
		rightX, rightY := -forwardY, forwardX
		lateral := rng.Float64()*8 - 4
		spawnDistance := game.PlayerR + 7
		spawnX := game.PlayerX - forwardX*spawnDistance + rightX*lateral
		spawnY := game.PlayerY - forwardY*spawnDistance + rightY*lateral

		trailAngle := game.PlayerAngle + math.Pi + (rng.Float64()-.5)*.42
		trailSpeed := 72 + rng.Float64()*58
		game.Particles = append(game.Particles, Particle{
			X: spawnX, Y: spawnY,
			VX:   math.Cos(trailAngle)*trailSpeed + game.PlayerVX*.10,
			VY:   math.Sin(trailAngle)*trailSpeed + game.PlayerVY*.10,
			Life: .35, Size: 2.5, Kind: 0,
		})
	}
}

func clampPlayer() {
	w, h := float64(maxInt(game.Width, 1)), float64(maxInt(game.Height, 1))
	left, top := arenaMargin, 86.0
	right, bottom := w-arenaMargin, h-arenaMargin
	game.PlayerX = clamp(game.PlayerX, left+game.PlayerR, right-game.PlayerR)
	game.PlayerY = clamp(game.PlayerY, top+game.PlayerR, bottom-game.PlayerR)
}

func tryDash() {
	if game.DashCooldown > 0 || game.State != statePlaying {
		return
	}
	var dx, dy float64
	if game.Keys[vkA] || game.Keys[vkLeft] {
		dx--
	}
	if game.Keys[vkD] || game.Keys[vkRight] {
		dx++
	}
	if game.Keys[vkW] || game.Keys[vkUp] {
		dy--
	}
	if game.Keys[vkS] || game.Keys[vkDown] {
		dy++
	}
	if dx == 0 && dy == 0 {
		vx, vy := game.PlayerVX, game.PlayerVY
		if math.Hypot(vx, vy) < 5 {
			dy = -1
		} else {
			dx, dy = vx, vy
		}
	}
	n := math.Hypot(dx, dy)
	game.DashDirX, game.DashDirY = dx/n, dy/n
	game.PlayerTargetAngle = math.Atan2(game.DashDirY, game.DashDirX)
	game.DashTime = .14
	game.DashCooldown = 1.15
	game.Invuln = math.Max(game.Invuln, .23)
	game.Shake = .12
	for i := 0; i < 18; i++ {
		a := rng.Float64() * math.Pi * 2
		sp := 70 + rng.Float64()*180
		game.Particles = append(game.Particles, Particle{X: game.PlayerX, Y: game.PlayerY, VX: math.Cos(a) * sp, VY: math.Sin(a) * sp, Life: .45, Size: 2 + rng.Float64()*3, Kind: 1})
	}
}

func usePulse() {
	if game.Pulse <= 0 || game.State != statePlaying {
		return
	}
	game.Pulse--
	game.PulseFlash = .45
	game.Invuln = math.Max(game.Invuln, .55)
	game.Shake = .35
	cleared := 0
	for i := range game.Bullets {
		b := &game.Bullets[i]
		d := math.Hypot(b.X-game.PlayerX, b.Y-game.PlayerY)
		if d < 260 {
			b.Life = 0
			cleared++
			for n := 0; n < 2; n++ {
				a := rng.Float64() * math.Pi * 2
				game.Particles = append(game.Particles, Particle{X: b.X, Y: b.Y, VX: math.Cos(a) * (40 + rng.Float64()*90), VY: math.Sin(a) * (40 + rng.Float64()*90), Life: .45, Size: 2.5, Kind: 2})
			}
		}
	}
	game.Score += float64(cleared * 12)
}

func updateDirector(dt float64, stage *StagePackage) {
	phaseIndex := 0
	for i := range stage.Phases {
		if game.StageTime >= stage.Phases[i].At {
			phaseIndex = i
		}
	}
	if phaseIndex != game.PhaseIndex || game.PhaseName == "진입" {
		game.PhaseIndex = phaseIndex
		game.PhaseName = stage.Phases[phaseIndex].Name
		game.PatternClock = math.Min(game.PatternClock, .5)
		if phaseIndex > 0 {
			game.Pulse = minInt(3, game.Pulse+1)
			game.Invuln = math.Max(game.Invuln, .7)
		}
	}
	phase := stage.Phases[phaseIndex]
	game.Intensity = phase.Intensity * baseDifficultyMultiplier * (1 + .18*game.StageTime/stage.DurationSeconds)

	game.PatternClock -= dt
	game.ShotClock -= dt
	if game.PatternRemaining <= 0 {
		if game.PatternClock <= 0 {
			game.PatternType = chooseWeightedPattern(phase.Patterns)
			game.PatternRemaining = patternBurstDuration(game.PatternType)
			game.ShotClock = 0
			game.PatternClock = patternBurstDuration(game.PatternType) + 0.7
		}
		return
	}
	game.PatternRemaining -= dt
	if game.ShotClock <= 0 {
		schedulePattern(game.PatternType, game.Intensity)
		game.ShotClock = patternInterval(game.PatternType) / clamp(game.Intensity, .75, 2.2)
	}
}

func chooseWeightedPattern(entries []PatternEntry) string {
	total := 0
	for _, p := range entries {
		if validPatterns[p.Type] && p.Weight > 0 {
			total += p.Weight
		}
	}
	if total <= 0 {
		return "rain"
	}
	roll := rng.Intn(total)
	for _, p := range entries {
		if !validPatterns[p.Type] || p.Weight <= 0 {
			continue
		}
		if roll < p.Weight {
			return p.Type
		}
		roll -= p.Weight
	}
	return "rain"
}

func patternBurstDuration(kind string) float64 {
	switch kind {
	case "laser", "wall", "boss_wall":
		return 3.2
	case "ring", "cross", "bloom", "sniper":
		return 3.5
	default:
		return 4.0
	}
}

func patternInterval(kind string) float64 {
	switch kind {
	case "rain":
		return .34
	case "aimed_fan":
		return .82
	case "side_stream":
		return .28
	case "laser":
		return 1.38
	case "ring":
		return 1.15
	case "wall":
		return 1.55
	case "spiral":
		return .34
	case "cross":
		return 1.12
	case "boss_spiral":
		return .25
	case "sniper":
		return .78
	case "boss_wall":
		return 1.18
	case "bloom":
		return .78
	default:
		return .5
	}
}

func schedulePattern(kind string, scale float64) {
	switch kind {
	case "rain":
		scheduleRain(scale)
	case "aimed_fan":
		scheduleAimedFan(scale)
	case "side_stream":
		scheduleSideStream(scale)
	case "laser":
		scheduleLaser(scale)
	case "ring":
		scheduleRing(scale)
	case "wall":
		scheduleWall(scale)
	case "spiral":
		scheduleSpiral(scale, 2, false)
	case "cross":
		scheduleCross(scale)
	case "boss_spiral":
		scheduleSpiral(scale, 3, true)
	case "sniper":
		scheduleSniper(scale)
	case "boss_wall":
		scheduleBossWall(scale)
	case "bloom":
		scheduleBloom(scale)
	default:
		scheduleRain(scale)
	}
}

func addWarning(w Warning) {
	if w.Total <= 0 {
		w.Total = w.Life
	}
	game.Warnings = append(game.Warnings, w)
}

func queueAttack(a PendingAttack, warningTime float64) {
	a.Delay = warningTime
	game.Pending = append(game.Pending, a)
}

func scheduleRain(scale float64) {
	count := 1
	if scale > 1.35 {
		count = 2
	}
	for i := 0; i < count; i++ {
		x := arenaMargin + rng.Float64()*(float64(game.Width)-arenaMargin*2)
		y := 86.0
		vx := rng.Float64()*44 - 22
		vy := (155 + rng.Float64()*110) * scale
		warn := .62
		addWarning(Warning{Shape: warningCircle, X1: x, Y1: y, Radius: 13, Life: warn, Total: warn, Kind: 0})
		addWarning(Warning{Shape: warningLine, X1: x, Y1: y, X2: x + vx*.32, Y2: y + vy*.32, Life: warn, Total: warn, Kind: 0})
		queueAttack(PendingAttack{AttackType: attackSingle, X: x, Y: y, VX: vx, VY: vy, Radius: 5, Kind: 0}, warn)
	}
}

func scheduleAimedFan(scale float64) {
	x := arenaMargin + rng.Float64()*(float64(game.Width)-arenaMargin*2)
	y := 88.0
	base := math.Atan2(game.PlayerY-y, game.PlayerX-x)
	count := 5 + int(clamp(scale-1, 0, 1.5)*2)
	spread := .58
	speed := 182 * scale
	warn := .72
	for i := 0; i < count; i++ {
		t := float64(i)/float64(maxInt(1, count-1)) - .5
		a := base + t*spread
		addWarning(Warning{Shape: warningLine, X1: x, Y1: y, X2: x + math.Cos(a)*125, Y2: y + math.Sin(a)*125, Life: warn, Total: warn, Kind: 1})
	}
	addWarning(Warning{Shape: warningCircle, X1: x, Y1: y, Radius: 16, Life: warn, Total: warn, Kind: 1})
	queueAttack(PendingAttack{AttackType: attackFan, X: x, Y: y, Angle: base, Spread: spread, Speed: speed, Count: count, Radius: 6, Kind: 1}, warn)
}

func scheduleSideStream(scale float64) {
	fromLeft := rng.Intn(2) == 0
	y := 105 + rng.Float64()*(float64(game.Height)-155)
	x := arenaMargin
	vx := 205 * scale
	if !fromLeft {
		x = float64(game.Width) - arenaMargin
		vx = -vx
	}
	vy := rng.Float64()*55 - 27
	warn := .58
	addWarning(Warning{Shape: warningCircle, X1: x, Y1: y, Radius: 12, Life: warn, Total: warn, Kind: 2})
	addWarning(Warning{Shape: warningLine, X1: x, Y1: y, X2: x + vx*.55, Y2: y + vy*.55, Life: warn, Total: warn, Kind: 2})
	queueAttack(PendingAttack{AttackType: attackSingle, X: x, Y: y, VX: vx, VY: vy, Radius: 5, Kind: 2}, warn)
}

func scheduleLaser(scale float64) {
	x1 := arenaMargin + rng.Float64()*(float64(game.Width)-arenaMargin*2)
	y1 := 86.0
	a := math.Atan2(game.PlayerY-y1, game.PlayerX-x1)
	length := float64(game.Width+game.Height) * 1.2
	x2 := x1 + math.Cos(a)*length
	y2 := y1 + math.Sin(a)*length
	warn := .78
	addWarning(Warning{Shape: warningLine, X1: x1, Y1: y1, X2: x2, Y2: y2, Life: warn, Total: warn, Kind: 3})
	addWarning(Warning{Shape: warningCircle, X1: x1, Y1: y1, Radius: 17, Life: warn, Total: warn, Kind: 3})
	queueAttack(PendingAttack{AttackType: attackLaser, X: x1, Y: y1, X2: x2, Y2: y2, Width: 18 + 2*(scale-1), ActiveTime: .40, Kind: 3}, warn)
}

func scheduleRing(scale float64) {
	x := 120 + rng.Float64()*(float64(game.Width)-240)
	y := 140 + rng.Float64()*(float64(game.Height)-260)
	count := 15 + int(8*clamp(scale-1, 0, 1))
	warn := .72
	addWarning(Warning{Shape: warningCircle, X1: x, Y1: y, Radius: 24, Life: warn, Total: warn, Kind: 4})
	for i := 0; i < 8; i++ {
		a := float64(i) * math.Pi / 4
		addWarning(Warning{Shape: warningLine, X1: x, Y1: y, X2: x + math.Cos(a)*52, Y2: y + math.Sin(a)*52, Life: warn, Total: warn, Kind: 4})
	}
	queueAttack(PendingAttack{AttackType: attackRing, X: x, Y: y, Angle: game.StageTime * .55, Speed: 118 * scale, Count: count, Radius: 5.5, Kind: 4}, warn)
}

func scheduleWall(scale float64) {
	gapY := 135 + rng.Float64()*(float64(game.Height)-225)
	side := rng.Intn(2)
	warn := .72
	x := arenaMargin
	if side == 1 {
		x = float64(game.Width) - arenaMargin
	}
	for y := 100.0; y < float64(game.Height)-25; y += 28 {
		if math.Abs(y-gapY) < 65 {
			continue
		}
		addWarning(Warning{Shape: warningCircle, X1: x, Y1: y, Radius: 9, Life: warn, Total: warn, Kind: 5})
	}
	queueAttack(PendingAttack{AttackType: attackWall, Side: side, Gap: gapY, Speed: 168 * scale, Radius: 8, Kind: 5}, warn)
}

func scheduleSpiral(scale float64, arms int, boss bool) {
	x, y := float64(game.Width)*.5, 118.0
	a := game.StageTime * 3.2
	warn := .55
	kind := 6
	if boss {
		kind = 8
	}
	addWarning(Warning{Shape: warningCircle, X1: x, Y1: y, Radius: 20, Life: warn, Total: warn, Kind: kind})
	for i := 0; i < arms; i++ {
		angle := a + float64(i)*math.Pi*2/float64(arms)
		addWarning(Warning{Shape: warningLine, X1: x, Y1: y, X2: x + math.Cos(angle)*72, Y2: y + math.Sin(angle)*72, Life: warn, Total: warn, Kind: kind})
	}
	queueAttack(PendingAttack{AttackType: attackRing, X: x, Y: y, Angle: a, Speed: 172 * scale, Count: arms, Radius: 5.5, Kind: kind}, warn)
}

func scheduleCross(scale float64) {
	x := 120 + rng.Float64()*(float64(game.Width)-240)
	y := 140 + rng.Float64()*(float64(game.Height)-260)
	a := game.StageTime * .25
	warn := .68
	addWarning(Warning{Shape: warningCircle, X1: x, Y1: y, Radius: 19, Life: warn, Total: warn, Kind: 7})
	for i := 0; i < 4; i++ {
		angle := a + float64(i)*math.Pi/2
		addWarning(Warning{Shape: warningLine, X1: x, Y1: y, X2: x + math.Cos(angle)*90, Y2: y + math.Sin(angle)*90, Life: warn, Total: warn, Kind: 7})
	}
	queueAttack(PendingAttack{AttackType: attackRing, X: x, Y: y, Angle: a, Speed: 207 * scale, Count: 4, Radius: 6, Kind: 7}, warn)
}

func scheduleSniper(scale float64) {
	x := 75 + rng.Float64()*(float64(game.Width)-150)
	y := 88.0
	base := math.Atan2(game.PlayerY-y, game.PlayerX-x)
	count := 5
	spread := .30
	warn := .82
	for i := 0; i < count; i++ {
		t := float64(i)/float64(count-1) - .5
		a := base + t*spread
		addWarning(Warning{Shape: warningLine, X1: x, Y1: y, X2: x + math.Cos(a)*210, Y2: y + math.Sin(a)*210, Life: warn, Total: warn, Kind: 9})
	}
	addWarning(Warning{Shape: warningCircle, X1: x, Y1: y, Radius: 18, Life: warn, Total: warn, Kind: 9})
	queueAttack(PendingAttack{AttackType: attackFan, X: x, Y: y, Angle: base, Spread: spread, Speed: 285 * scale, Count: count, Radius: 5, Kind: 9}, warn)
}

func scheduleBossWall(scale float64) {
	side := rng.Intn(4)
	warn := .72
	gap := 120 + rng.Float64()*math.Max(80, float64(game.Height)-240)
	if side < 2 {
		x := arenaMargin
		if side == 1 {
			x = float64(game.Width) - arenaMargin
		}
		for y := 100.0; y < float64(game.Height)-20; y += 24 {
			if math.Abs(y-gap) < 52 {
				continue
			}
			addWarning(Warning{Shape: warningCircle, X1: x, Y1: y, Radius: 8, Life: warn, Total: warn, Kind: 10})
		}
	} else {
		gap = 100 + rng.Float64()*(float64(game.Width)-200)
		y := 86.0
		if side == 3 {
			y = float64(game.Height) - arenaMargin
		}
		for x := 45.0; x < float64(game.Width)-20; x += 25 {
			if math.Abs(x-gap) < 55 {
				continue
			}
			addWarning(Warning{Shape: warningCircle, X1: x, Y1: y, Radius: 8, Life: warn, Total: warn, Kind: 10})
		}
	}
	queueAttack(PendingAttack{AttackType: attackWall, Side: side, Gap: gap, Speed: 220 * scale, Radius: 7, Kind: 10}, warn)
}

func scheduleBloom(scale float64) {
	x := 120 + rng.Float64()*(float64(game.Width)-240)
	y := 125 + rng.Float64()*(float64(game.Height)-225)
	warn := .68
	addWarning(Warning{Shape: warningCircle, X1: x, Y1: y, Radius: 28, Life: warn, Total: warn, Kind: 11})
	for i := 0; i < 12; i++ {
		a := float64(i) * math.Pi * 2 / 12
		addWarning(Warning{Shape: warningLine, X1: x, Y1: y, X2: x + math.Cos(a)*64, Y2: y + math.Sin(a)*64, Life: warn, Total: warn, Kind: 11})
	}
	queueAttack(PendingAttack{AttackType: attackBloom, X: x, Y: y, Angle: math.Sin(game.StageTime*.7) * .8, Speed: 112 * scale, Count: 18, Radius: 5, Kind: 11, AlternateSpeeds: true}, warn)
}

func updatePending(dt float64) {
	out := game.Pending[:0]
	for _, a := range game.Pending {
		a.Delay -= dt
		if a.Delay <= 0 {
			executeAttack(a)
			continue
		}
		out = append(out, a)
	}
	game.Pending = out
}

func executeAttack(a PendingAttack) {
	switch a.AttackType {
	case attackSingle:
		addBullet(a.X, a.Y, a.VX, a.VY, a.Radius, a.Kind)
	case attackFan:
		for i := 0; i < a.Count; i++ {
			t := float64(i)/float64(maxInt(1, a.Count-1)) - .5
			ang := a.Angle + t*a.Spread
			addBullet(a.X, a.Y, math.Cos(ang)*a.Speed, math.Sin(ang)*a.Speed, a.Radius, a.Kind)
		}
	case attackRing:
		for i := 0; i < a.Count; i++ {
			ang := a.Angle + float64(i)*math.Pi*2/float64(a.Count)
			addBullet(a.X, a.Y, math.Cos(ang)*a.Speed, math.Sin(ang)*a.Speed, a.Radius, a.Kind)
		}
	case attackWall:
		executeWall(a)
	case attackLaser:
		game.Lasers = append(game.Lasers, Laser{X1: a.X, Y1: a.Y, X2: a.X2, Y2: a.Y2, ActiveLeft: a.ActiveTime, ActiveTotal: a.ActiveTime, Width: a.Width, Kind: a.Kind})
	case attackBloom:
		for i := 0; i < a.Count; i++ {
			ang := a.Angle + float64(i)*math.Pi*2/float64(a.Count)
			sp := a.Speed
			if a.AlternateSpeeds {
				sp += float64((i % 3) * 38)
			}
			addBullet(a.X, a.Y, math.Cos(ang)*sp, math.Sin(ang)*sp, a.Radius, a.Kind)
		}
	}
}

func executeWall(a PendingAttack) {
	if a.Side < 2 {
		x := arenaMargin
		vx := a.Speed
		if a.Side == 1 {
			x = float64(game.Width) - arenaMargin
			vx = -vx
		}
		step := 28.0
		if a.Kind == 10 {
			step = 24
		}
		for y := 100.0; y < float64(game.Height)-20; y += step {
			gapSize := 65.0
			if a.Kind == 10 {
				gapSize = 52
			}
			if math.Abs(y-a.Gap) < gapSize {
				continue
			}
			addBullet(x, y, vx, 0, a.Radius, a.Kind)
		}
		return
	}
	y := 86.0
	vy := a.Speed
	if a.Side == 3 {
		y = float64(game.Height) - arenaMargin
		vy = -vy
	}
	for x := 45.0; x < float64(game.Width)-20; x += 25 {
		if math.Abs(x-a.Gap) < 55 {
			continue
		}
		addBullet(x, y, 0, vy, a.Radius, a.Kind)
	}
}

func addBullet(x, y, vx, vy, radius float64, kind int) {
	game.Bullets = append(game.Bullets, Bullet{X: x, Y: y, VX: vx, VY: vy, Radius: radius, Kind: kind, Life: 14})
}

func updateBullets(dt float64) {
	out := game.Bullets[:0]
	for i := range game.Bullets {
		b := game.Bullets[i]
		b.X += b.VX * dt
		b.Y += b.VY * dt
		b.Life -= dt
		if b.Life <= 0 || b.X < -80 || b.X > float64(game.Width)+80 || b.Y < 20 || b.Y > float64(game.Height)+80 {
			continue
		}
		d := math.Hypot(b.X-game.PlayerX, b.Y-game.PlayerY)
		hitR := b.Radius + game.PlayerR*.55
		if d < hitR && game.Invuln <= 0 {
			playerHit()
			continue
		}
		grazeR := b.Radius + 28
		if !b.Grazed && d < grazeR && d >= hitR {
			b.Grazed = true
			game.Graze++
			game.Combo++
			game.ComboTimer = 2.2
			game.Score += float64(16 + game.Combo*2)
			save.TotalGraze++
			if game.Graze%35 == 0 {
				game.Pulse = minInt(3, game.Pulse+1)
			}
			for n := 0; n < 3; n++ {
				a := rng.Float64() * math.Pi * 2
				game.Particles = append(game.Particles, Particle{X: b.X, Y: b.Y, VX: math.Cos(a) * 65, VY: math.Sin(a) * 65, Life: .32, Size: 2.5, Kind: 4})
			}
		}
		out = append(out, b)
	}
	game.Bullets = out
}

func updateLasers(dt float64) {
	out := game.Lasers[:0]
	for _, laser := range game.Lasers {
		laser.ActiveLeft -= dt
		if laser.ActiveLeft > 0 {
			d := pointSegmentDistance(game.PlayerX, game.PlayerY, laser.X1, laser.Y1, laser.X2, laser.Y2)
			if d <= laser.Width*.5+game.PlayerR*.55 && game.Invuln <= 0 {
				playerHit()
			}
			out = append(out, laser)
		}
	}
	game.Lasers = out
}

func updateWarnings(dt float64) {
	out := game.Warnings[:0]
	for _, w := range game.Warnings {
		w.Life -= dt
		if w.Life > 0 {
			out = append(out, w)
		}
	}
	game.Warnings = out
}

func updateParticles(dt float64) {
	out := game.Particles[:0]
	for _, p := range game.Particles {
		p.X += p.VX * dt
		p.Y += p.VY * dt
		p.VX *= math.Pow(.12, dt)
		p.VY *= math.Pow(.12, dt)
		p.Life -= dt
		if p.Life > 0 {
			out = append(out, p)
		}
	}
	game.Particles = out
}

func playerHit() {
	game.HP--
	game.Invuln = 1.5
	game.Combo = 0
	game.ComboTimer = 0
	game.Shake = .5
	for i := 0; i < 35; i++ {
		a := rng.Float64() * math.Pi * 2
		sp := 80 + rng.Float64()*240
		game.Particles = append(game.Particles, Particle{X: game.PlayerX, Y: game.PlayerY, VX: math.Cos(a) * sp, VY: math.Sin(a) * sp, Life: .7, Size: 2 + rng.Float64()*4, Kind: 5})
	}
	if game.HP <= 0 {
		endRun(false)
	}
}

func completeRun() {
	endRun(true)
}

func endRun(cleared bool) {
	// A timer tick can contain several fixed simulation steps. Once a run has
	// ended, ignore any duplicate completion/death request from the same tick.
	if game.State != statePlaying {
		return
	}
	stage := currentStage()
	if stage == nil {
		return
	}
	if cleared {
		game.State = stateClear
		game.Score += 10000
	} else {
		game.State = stateGameOver
	}
	score := int(game.Score)
	game.NewRecord = score > save.BestScore
	if score > save.BestScore {
		save.BestScore = score
	}
	phaseNumber := game.PhaseIndex + 1
	if phaseNumber > save.BestWave {
		save.BestWave = phaseNumber
	}
	if game.StageTime > save.BestTime {
		save.BestTime = game.StageTime
	}
	if save.Records == nil {
		save.Records = map[string]StageRecord{}
	}
	rec := save.Records[stage.ID]
	if score > rec.BestScore {
		rec.BestScore = score
	}
	if game.StageTime > rec.BestTime {
		rec.BestTime = game.StageTime
	}
	if cleared {
		rec.Clears++
	}
	save.Records[stage.ID] = rec
	saveAsync()
	clearKeys()
}

func drawFrame(targetDC uintptr) {
	if memDC == 0 || game.Width <= 0 || game.Height <= 0 {
		return
	}
	ox, oy := 0, 0
	if game.Shake > 0 && game.State == statePlaying {
		ox = rng.Intn(9) - 4
		oy = rng.Intn(9) - 4
	}
	drawScene(memDC, ox, oy)
	procBitBlt.Call(targetDC, 0, 0, uintptr(game.Width), uintptr(game.Height), memDC, 0, 0, 0x00CC0020)
}

func drawScene(dc uintptr, ox, oy int) {
	drawBackground(dc, ox, oy)
	drawArena(dc, ox, oy)
	if game.State != stateMenu {
		drawWarnings(dc, ox, oy)
		drawLasers(dc, ox, oy)
		drawBullets(dc, ox, oy)
		drawParticles(dc, ox, oy)
		drawPlayer(dc, ox, oy)
		drawHUD(dc)
	}
	switch game.State {
	case stateMenu:
		drawMenu(dc)
	case statePaused:
		drawPause(dc)
	case stateGameOver:
		drawResult(dc, false)
	case stateClear:
		drawResult(dc, true)
	}
}

func themeColor(value string, fallback uint32) uint32 {
	c, ok := parseHexColor(value)
	if !ok {
		return fallback
	}
	return c
}

func drawBackground(dc uintptr, ox, oy int) {
	stage := currentStage()
	bg := rgb(6, 10, 24)
	bgAlt := rgb(10, 18, 38)
	grid := rgb(20, 38, 66)
	if stage != nil {
		bg = themeColor(stage.Theme.Background, bg)
		bgAlt = themeColor(stage.Theme.BackgroundAlt, bgAlt)
		grid = themeColor(stage.Theme.Grid, grid)
	}
	fill(dc, rect{0, 0, int32(game.Width), int32(game.Height)}, bg)
	for y := 82; y < game.Height; y += 44 {
		line(dc, 0+ox, y+oy, game.Width+ox, y+oy, mixColor(bg, grid, .52), 1)
	}
	for x := 0; x < game.Width; x += 48 {
		line(dc, x+ox, 82+oy, x+ox, game.Height+oy, mixColor(bg, grid, .36), 1)
	}
	for i := 0; i < 32; i++ {
		x := (i*137 + int(game.StageTime*13)) % maxInt(1, game.Width)
		y := 90 + (i*83)%maxInt(1, game.Height-110)
		circle(dc, x+ox, y+oy, 1+(i%2), bgAlt, bgAlt, 1)
	}
}

func drawArena(dc uintptr, ox, oy int) {
	stage := currentStage()
	accent := rgb(73, 194, 255)
	grid := rgb(48, 93, 139)
	if stage != nil {
		accent = themeColor(stage.Theme.Accent, accent)
		grid = themeColor(stage.Theme.Grid, grid)
	}
	r := rect{int32(arenaMargin) + int32(ox), 84 + int32(oy), int32(game.Width) - int32(arenaMargin) + int32(ox), int32(game.Height) - int32(arenaMargin) + int32(oy)}
	roundOutline(dc, r, 10, grid, 2)
	line(dc, int(r.Left), int(r.Top)+2, int(r.Right), int(r.Top)+2, accent, 1)
}

func warningColor(kind int, pulse float64) uint32 {
	stage := currentStage()
	danger := rgb(255, 74, 96)
	if stage != nil {
		danger = themeColor(stage.Theme.Danger, danger)
	}
	return mixColor(rgb(92, 22, 42), danger, pulse)
}

func drawWarnings(dc uintptr, ox, oy int) {
	for _, w := range game.Warnings {
		progress := 1 - w.Life/w.Total
		pulse := .28 + .72*math.Abs(math.Sin(progress*math.Pi*10))
		c := warningColor(w.Kind, pulse)
		width := 2
		if w.Life < .18 {
			width = 4
		}
		switch w.Shape {
		case warningLine:
			line(dc, int(w.X1)+ox, int(w.Y1)+oy, int(w.X2)+ox, int(w.Y2)+oy, c, width)
		case warningCircle:
			circleOutline(dc, int(w.X1)+ox, int(w.Y1)+oy, maxInt(3, int(w.Radius)), c, width)
		case warningRect:
			roundOutline(dc, rect{int32(w.X1) + int32(ox), int32(w.Y1) + int32(oy), int32(w.X2) + int32(ox), int32(w.Y2) + int32(oy)}, 4, c, width)
		}
	}
}

func drawLasers(dc uintptr, ox, oy int) {
	for _, laser := range game.Lasers {
		x1, y1 := int(laser.X1)+ox, int(laser.Y1)+oy
		x2, y2 := int(laser.X2)+ox, int(laser.Y2)+oy
		pulse := .75 + .25*math.Sin((laser.ActiveTotal-laser.ActiveLeft)*45)
		outer := maxInt(12, int(laser.Width+10))
		middle := maxInt(7, int(laser.Width))
		c := warningColor(laser.Kind, pulse)
		line(dc, x1, y1, x2, y2, rgb(76, 8, 24), outer)
		line(dc, x1, y1, x2, y2, c, middle)
		line(dc, x1, y1, x2, y2, rgb(255, 238, 238), 3)
	}
}

func bulletColor(kind int) uint32 {
	stage := currentStage()
	fallback := []uint32{rgb(71, 207, 255), rgb(255, 92, 153), rgb(151, 108, 255), rgb(255, 76, 76), rgb(99, 235, 198), rgb(255, 186, 71), rgb(113, 156, 255), rgb(255, 116, 232), rgb(67, 230, 255), rgb(255, 72, 116), rgb(255, 197, 83), rgb(184, 101, 255)}
	if stage != nil && len(stage.Theme.BulletPalette) > 0 {
		if c, ok := parseHexColor(stage.Theme.BulletPalette[kind%len(stage.Theme.BulletPalette)]); ok {
			return c
		}
	}
	return fallback[kind%len(fallback)]
}

func drawBullets(dc uintptr, ox, oy int) {
	for _, b := range game.Bullets {
		x, y := int(b.X)+ox, int(b.Y)+oy
		c := bulletColor(b.Kind)
		glow := mixColor(rgb(35, 43, 72), c, .4)
		circle(dc, x, y, int(b.Radius+3), glow, glow, 1)
		circle(dc, x, y, int(b.Radius), c, rgb(245, 252, 255), 1)
		if b.Kind%3 == 1 {
			circle(dc, x, y, maxInt(1, int(b.Radius/3)), rgb(255, 255, 255), rgb(255, 255, 255), 1)
		}
	}
}

func drawParticles(dc uintptr, ox, oy int) {
	for _, p := range game.Particles {
		colors := []uint32{rgb(76, 203, 255), rgb(117, 246, 255), rgb(255, 255, 255), rgb(101, 255, 190), rgb(255, 232, 96), rgb(255, 78, 103)}
		c := colors[p.Kind%len(colors)]
		s := maxInt(1, int(p.Size*clamp(p.Life/.5, .25, 1)))
		circle(dc, int(p.X)+ox, int(p.Y)+oy, s, c, c, 1)
	}
}

func drawPlayer(dc uintptr, ox, oy int) {
	x, y := int(game.PlayerX)+ox, int(game.PlayerY)+oy
	visible := game.Invuln <= 0 || int(game.StageTime*18)%2 == 0
	if !visible {
		return
	}
	if game.PulseFlash > 0 {
		r := int(260 * (1 - game.PulseFlash/.45))
		if r > 0 {
			circleOutline(dc, x, y, r, rgb(104, 235, 255), 3)
		}
	}
	if game.DashTime > 0 {
		circle(dc, x, y, 19, rgb(35, 99, 128), rgb(67, 221, 255), 2)
	}
	fx, fy := math.Cos(game.PlayerAngle), math.Sin(game.PlayerAngle)
	rx, ry := -fy, fx
	noseX, noseY := float64(x)+fx*14, float64(y)+fy*14
	rearX, rearY := float64(x)-fx*8, float64(y)-fy*8
	innerX, innerY := float64(x)-fx*2, float64(y)-fy*2
	pts := []point{
		{int32(math.Round(noseX)), int32(math.Round(noseY))},
		{int32(math.Round(rearX + rx*10)), int32(math.Round(rearY + ry*10))},
		{int32(math.Round(innerX)), int32(math.Round(innerY))},
		{int32(math.Round(rearX - rx*10)), int32(math.Round(rearY - ry*10))},
	}
	polygon(dc, pts, rgb(71, 228, 255), rgb(228, 255, 255), 2)
	circle(dc, x, y, 3, rgb(255, 255, 255), rgb(255, 255, 255), 1)
	if game.Keys[vkSpace] {
		circleOutline(dc, x, y, 18, rgb(121, 252, 255), 1)
	}
}

func drawHUD(dc uintptr) {
	stage := currentStage()
	accent := rgb(112, 231, 255)
	if stage != nil {
		accent = themeColor(stage.Theme.Accent, accent)
	}
	fill(dc, rect{0, 0, int32(game.Width), 76}, rgb(8, 13, 29))
	line(dc, 0, 75, game.Width, 75, rgb(44, 85, 128), 1)
	stageName := "STAGE"
	duration := defaultDuration
	if stage != nil {
		stageName = stage.Name
		duration = stage.DurationSeconds
	}
	drawText(dc, stageName, rect{24, 8, 300, 36}, fontMedium, accent, dtLeft|dtVCenter|dtSingleLine)
	drawText(dc, fmt.Sprintf("PHASE %d · %s", game.PhaseIndex+1, game.PhaseName), rect{24, 37, 320, 68}, fontTiny, rgb(129, 149, 177), dtLeft|dtVCenter|dtSingleLine)

	remaining := math.Max(0, duration-game.StageTime)
	drawText(dc, formatTime(remaining), rect{int32(game.Width/2 - 100), 8, int32(game.Width/2 + 100), 46}, fontLarge, rgb(245, 249, 255), dtCenter|dtVCenter|dtSingleLine)
	drawText(dc, fmt.Sprintf("SCORE %08d", int(game.Score)), rect{int32(game.Width/2 - 130), 45, int32(game.Width/2 + 130), 70}, fontTiny, accent, dtCenter|dtVCenter|dtSingleLine)

	hx := game.Width - 220
	drawText(dc, "CORE", rect{int32(hx), 10, int32(hx + 60), 34}, fontTiny, rgb(137, 151, 180), dtLeft|dtVCenter|dtSingleLine)
	for i := 0; i < game.MaxHP; i++ {
		c := rgb(57, 65, 90)
		if i < game.HP {
			c = rgb(255, 74, 112)
		}
		diamond(dc, hx+18+i*26, 47, 8, c)
	}
	drawText(dc, fmt.Sprintf("PULSE %d", game.Pulse), rect{int32(hx + 92), 33, int32(game.Width - 18), 61}, fontSmall, accent, dtLeft|dtVCenter|dtSingleLine)

	pct := clamp(game.StageTime/duration, 0, 1)
	bar := rect{int32(game.Width/2 - 160), 70, int32(game.Width/2 + 160), 74}
	fill(dc, bar, rgb(30, 40, 64))
	fill(dc, rect{bar.Left, bar.Top, bar.Left + int32(float64(bar.Right-bar.Left)*pct), bar.Bottom}, accent)

	dashPct := 1.0
	if game.DashCooldown > 0 {
		dashPct = 1 - clamp(game.DashCooldown/1.15, 0, 1)
	}
	dbar := rect{20, int32(game.Height - 18), 170, int32(game.Height - 12)}
	fill(dc, dbar, rgb(28, 38, 58))
	fill(dc, rect{dbar.Left, dbar.Top, dbar.Left + int32(float64(dbar.Right-dbar.Left)*dashPct), dbar.Bottom}, accent)
	drawText(dc, "SHIFT 대시", rect{18, int32(game.Height - 43), 180, int32(game.Height - 21)}, fontTiny, rgb(128, 151, 180), dtLeft|dtVCenter|dtSingleLine)
	drawText(dc, fmt.Sprintf("GRAZE %d", game.Graze), rect{int32(game.Width - 170), int32(game.Height - 43), int32(game.Width - 18), int32(game.Height - 17)}, fontTiny, rgb(255, 222, 105), dtLeft|dtVCenter|dtSingleLine)
}

func drawMenu(dc uintptr) {
	overlay(dc, rgb(4, 8, 20))
	drawText(dc, "NEON CORE", rect{0, 28, int32(game.Width), 86}, fontTitle, rgb(85, 229, 255), dtCenter|dtVCenter|dtSingleLine)
	drawText(dc, "STAGE SELECT", rect{0, 82, int32(game.Width), 122}, fontMedium, rgb(242, 247, 255), dtCenter|dtVCenter|dtSingleLine)
	if len(stages) == 0 {
		drawText(dc, "stages 폴더에서 유효한 stage.json을 찾지 못했습니다.", rect{40, 250, int32(game.Width - 40), 310}, fontMedium, rgb(255, 90, 110), dtCenter|dtVCenter|dtWordBreak)
		return
	}
	stage := &stages[game.SelectedStage]
	accent := themeColor(stage.Theme.Accent, rgb(85, 229, 255))
	card := rect{105, 150, int32(game.Width - 105), 430}
	fill(dc, card, rgb(10, 17, 35))
	roundOutline(dc, card, 12, accent, 3)
	drawText(dc, fmt.Sprintf("%02d / %02d", game.SelectedStage+1, len(stages)), rect{125, 166, 240, 194}, fontTiny, rgb(130, 151, 181), dtLeft|dtVCenter|dtSingleLine)
	drawText(dc, stage.Difficulty, rect{int32(game.Width - 280), 166, int32(game.Width - 125), 194}, fontTiny, accent, dtCenter|dtVCenter|dtSingleLine)
	drawText(dc, stage.Name, rect{125, 200, int32(game.Width - 125), 252}, fontLarge, rgb(245, 249, 255), dtCenter|dtVCenter|dtSingleLine)
	drawText(dc, stage.Subtitle, rect{125, 248, int32(game.Width - 125), 282}, fontSmall, accent, dtCenter|dtVCenter|dtSingleLine)
	drawText(dc, stage.Description, rect{155, 296, int32(game.Width - 155), 356}, fontSmall, rgb(158, 178, 205), dtCenter|dtVCenter|dtWordBreak)
	rec := save.Records[stage.ID]
	status := "미클리어"
	if rec.Clears > 0 {
		status = fmt.Sprintf("클리어 %d회", rec.Clears)
	}
	drawText(dc, fmt.Sprintf("5분 생존 · %s · 최고 점수 %d", status, rec.BestScore), rect{125, 374, int32(game.Width - 125), 408}, fontTiny, rgb(120, 141, 170), dtCenter|dtVCenter|dtSingleLine)

	drawText(dc, "◀  A / D 또는 방향키로 선택  ▶", rect{0, 458, int32(game.Width), 494}, fontSmall, rgb(136, 159, 189), dtCenter|dtVCenter|dtSingleLine)
	blink := int(time.Now().UnixMilli()/500)%2 == 0
	c := accent
	if !blink {
		c = mixColor(rgb(38, 66, 88), accent, .45)
	}
	drawText(dc, "ENTER 또는 SPACE로 출격", rect{0, 502, int32(game.Width), 548}, fontMedium, c, dtCenter|dtVCenter|dtSingleLine)
	drawText(dc, "모든 공격은 실제 발생 위치에 경고가 먼저 표시됩니다.", rect{0, 560, int32(game.Width), 592}, fontTiny, rgb(120, 205, 230), dtCenter|dtVCenter|dtSingleLine)
	drawText(dc, "스테이지 추가: stages/<ID>/stage.json", rect{0, 594, int32(game.Width), 624}, fontTiny, rgb(91, 111, 140), dtCenter|dtVCenter|dtSingleLine)
}

func drawPause(dc uintptr) {
	overlay(dc, rgb(5, 8, 18))
	drawText(dc, "일시 정지", rect{0, int32(game.Height/2 - 86), int32(game.Width), int32(game.Height/2 - 16)}, fontTitle, rgb(230, 244, 255), dtCenter|dtVCenter|dtSingleLine)
	helper := "P / ESC / ENTER로 계속"
	if game.PausedByFocus {
		helper = "다른 창으로 이동해 자동 일시 정지됨 · ENTER로 계속"
	}
	drawText(dc, helper, rect{0, int32(game.Height/2 + 2), int32(game.Width), int32(game.Height/2 + 48)}, fontSmall, rgb(109, 220, 255), dtCenter|dtVCenter|dtSingleLine)
	drawText(dc, "M으로 스테이지 선택 화면", rect{0, int32(game.Height/2 + 52), int32(game.Width), int32(game.Height/2 + 92)}, fontSmall, rgb(142, 158, 185), dtCenter|dtVCenter|dtSingleLine)
}

func drawResult(dc uintptr, cleared bool) {
	stage := currentStage()
	overlay(dc, rgb(10, 5, 17))
	cy := game.Height / 2
	title := "CORE LOST"
	color := rgb(255, 78, 113)
	if cleared {
		title = "STAGE CLEAR"
		color = rgb(91, 255, 188)
	} else if game.NewRecord {
		title = "NEW RECORD"
		color = rgb(255, 223, 88)
	}
	drawText(dc, title, rect{0, int32(cy - 165), int32(game.Width), int32(cy - 95)}, fontTitle, color, dtCenter|dtVCenter|dtSingleLine)
	if stage != nil {
		drawText(dc, stage.Name, rect{0, int32(cy - 102), int32(game.Width), int32(cy - 62)}, fontMedium, rgb(145, 218, 242), dtCenter|dtVCenter|dtSingleLine)
	}
	drawText(dc, fmt.Sprintf("점수 %d", int(game.Score)), rect{0, int32(cy - 42), int32(game.Width), int32(cy + 8)}, fontLarge, rgb(245, 248, 255), dtCenter|dtVCenter|dtSingleLine)
	drawText(dc, fmt.Sprintf("생존 %s   ·   GRAZE %d", formatTime(game.StageTime), game.Graze), rect{0, int32(cy + 14), int32(game.Width), int32(cy + 54)}, fontSmall, rgb(155, 177, 206), dtCenter|dtVCenter|dtSingleLine)
	drawText(dc, "R / ENTER / SPACE로 재도전", rect{0, int32(cy + 88), int32(game.Width), int32(cy + 132)}, fontMedium, rgb(105, 226, 255), dtCenter|dtVCenter|dtSingleLine)
	drawText(dc, "M / ESC로 스테이지 선택", rect{0, int32(cy + 136), int32(game.Width), int32(cy + 174)}, fontSmall, rgb(134, 151, 179), dtCenter|dtVCenter|dtSingleLine)
}

func overlay(dc uintptr, c uint32) {
	fill(dc, rect{0, 0, int32(game.Width), int32(game.Height)}, c)
	for y := 0; y < game.Height; y += 8 {
		line(dc, 0, y, game.Width, y, rgb(12, 17, 33), 1)
	}
}

func setupPaths() {
	exe, err := os.Executable()
	if err != nil {
		savePath = "save.json"
		stagesDir = "stages"
		return
	}
	base := filepath.Dir(exe)
	savePath = filepath.Join(base, "save.json")
	stagesDir = filepath.Join(base, "stages")
}

func loadSave() {
	save.Records = map[string]StageRecord{}
	data, err := os.ReadFile(savePath)
	if err != nil {
		return
	}
	_ = json.Unmarshal(data, &save)
	if save.Records == nil {
		save.Records = map[string]StageRecord{}
	}
}

func saveAsync() {
	data, err := json.MarshalIndent(save, "", "  ")
	if err != nil {
		return
	}
	path := savePath
	go func(payload []byte) {
		tmp := path + ".tmp"
		if os.WriteFile(tmp, payload, 0644) == nil {
			_ = os.Rename(tmp, path)
		}
	}(append([]byte(nil), data...))
}

func saveNow() {
	data, err := json.MarshalIndent(save, "", "  ")
	if err != nil {
		return
	}
	tmp := savePath + ".tmp"
	if os.WriteFile(tmp, data, 0644) == nil {
		_ = os.Rename(tmp, savePath)
	}
}

func loadStages() {
	stages = nil
	entries, err := os.ReadDir(stagesDir)
	if err == nil {
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			path := filepath.Join(stagesDir, entry.Name(), "stage.json")
			stage, err := readStage(path)
			if err == nil {
				stages = append(stages, stage)
			}
		}
	}
	if len(stages) == 0 {
		stages = builtInFallbackStages()
	}
	sort.SliceStable(stages, func(i, j int) bool {
		if stages[i].Order == stages[j].Order {
			return stages[i].Name < stages[j].Name
		}
		return stages[i].Order < stages[j].Order
	})
}

func readStage(path string) (StagePackage, error) {
	var stage StagePackage
	data, err := os.ReadFile(path)
	if err != nil {
		return stage, err
	}
	if err := json.Unmarshal(data, &stage); err != nil {
		return stage, err
	}
	stage.SourcePath = path
	if err := validateStage(&stage); err != nil {
		return stage, err
	}
	return stage, nil
}

func validateStage(stage *StagePackage) error {
	stage.ID = strings.TrimSpace(stage.ID)
	stage.Name = strings.TrimSpace(stage.Name)
	if stage.ID == "" || stage.Name == "" {
		return fmt.Errorf("id and name required")
	}
	authoredDuration := stage.DurationSeconds
	if authoredDuration <= 0 {
		authoredDuration = defaultDuration
	}
	if authoredDuration < 30 {
		return fmt.Errorf("duration too short")
	}
	if len(stage.Phases) == 0 {
		return fmt.Errorf("at least one phase required")
	}
	// 모든 스테이지는 5분 규칙을 사용한다. 이전 10분 패키지는 구간 시간을 자동 압축한다.
	if math.Abs(authoredDuration-defaultDuration) > 0.001 {
		scale := defaultDuration / authoredDuration
		for i := range stage.Phases {
			stage.Phases[i].At *= scale
		}
	}
	stage.DurationSeconds = defaultDuration
	sort.SliceStable(stage.Phases, func(i, j int) bool { return stage.Phases[i].At < stage.Phases[j].At })
	if stage.Phases[0].At > 0 {
		stage.Phases[0].At = 0
	}
	for i := range stage.Phases {
		phase := &stage.Phases[i]
		if phase.Name == "" {
			phase.Name = fmt.Sprintf("구간 %d", i+1)
		}
		if phase.Intensity <= 0 {
			phase.Intensity = 1
		}
		filtered := phase.Patterns[:0]
		for _, p := range phase.Patterns {
			p.Type = strings.TrimSpace(strings.ToLower(p.Type))
			if validPatterns[p.Type] && p.Weight > 0 {
				filtered = append(filtered, p)
			}
		}
		phase.Patterns = filtered
		if len(phase.Patterns) == 0 {
			phase.Patterns = []PatternEntry{{Type: "rain", Weight: 1}}
		}
	}
	return nil
}

func builtInFallbackStages() []StagePackage {
	return []StagePackage{
		{
			SchemaVersion: 1, ID: "fallback", Name: "네온 코어", Subtitle: "기본 생존 훈련", Description: "기본 탄막과 레이저가 순차적으로 혼합됩니다.", Difficulty: "기본", Order: 1, DurationSeconds: defaultDuration,
			Theme:  StageTheme{Background: "#060A18", BackgroundAlt: "#0A1226", Grid: "#14304A", Accent: "#55E5FF", Danger: "#FF4A60", BulletPalette: []string{"#47CFFF", "#FF5C99", "#976CFF", "#FF4C4C"}},
			Phases: []StagePhase{{At: 0, Name: "초기화", Intensity: 1, Patterns: []PatternEntry{{"rain", 3}, {"aimed_fan", 2}, {"side_stream", 2}}}, {At: 60, Name: "교차 구역", Intensity: 1.08, Patterns: []PatternEntry{{"rain", 2}, {"ring", 2}, {"cross", 2}, {"laser", 1}}}, {At: 120, Name: "압축 구역", Intensity: 1.16, Patterns: []PatternEntry{{"wall", 2}, {"spiral", 3}, {"aimed_fan", 2}}}, {At: 180, Name: "코어 폭주", Intensity: 1.24, Patterns: []PatternEntry{{"boss_spiral", 3}, {"sniper", 2}, {"laser", 2}}}, {At: 240, Name: "최종 동기화", Intensity: 1.34, Patterns: []PatternEntry{{"boss_wall", 2}, {"bloom", 3}, {"laser", 2}, {"boss_spiral", 2}}}},
		},
	}
}

func requestPaint() {
	if hwnd != 0 {
		procInvalidateRect.Call(hwnd, 0, 0)
	}
}

func clearKeys() {
	for k := range game.Keys {
		game.Keys[k] = false
	}
}

func resizeBackBuffer(w, h int) {
	if w <= 0 || h <= 0 || (memDC != 0 && w == bufferW && h == bufferH) {
		return
	}
	if memDC != 0 {
		procSelectObject.Call(memDC, memOldBitmap)
		procDeleteObject.Call(memBitmap)
		procDeleteDC.Call(memDC)
		memDC, memBitmap, memOldBitmap = 0, 0, 0
	}
	dc, _, _ := user32.NewProc("GetDC").Call(hwnd)
	memDC, _, _ = procCreateCompatibleDC.Call(dc)
	memBitmap, _, _ = procCreateCompatibleBitmap.Call(dc, uintptr(w), uintptr(h))
	memOldBitmap, _, _ = procSelectObject.Call(memDC, memBitmap)
	user32.NewProc("ReleaseDC").Call(hwnd, dc)
	bufferW, bufferH = w, h
}

func createFonts() {
	fontTitle = createFont(48, 800)
	fontLarge = createFont(31, 700)
	fontMedium = createFont(21, 700)
	fontSmall = createFont(16, 500)
	fontTiny = createFont(13, 500)
}

func createFont(height, weight int) uintptr {
	face, _ := syscall.UTF16PtrFromString("Malgun Gothic")
	r, _, _ := procCreateFontW.Call(uintptr(-height), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(face)))
	return r
}

func cleanupGDI() {
	if memDC != 0 {
		procSelectObject.Call(memDC, memOldBitmap)
		procDeleteObject.Call(memBitmap)
		procDeleteDC.Call(memDC)
	}
	for _, f := range []uintptr{fontTitle, fontLarge, fontMedium, fontSmall, fontTiny} {
		if f != 0 {
			procDeleteObject.Call(f)
		}
	}
	for _, b := range brushCache {
		procDeleteObject.Call(b)
	}
	for _, p := range penCache {
		procDeleteObject.Call(p)
	}
}

func pointSegmentDistance(px, py, x1, y1, x2, y2 float64) float64 {
	dx, dy := x2-x1, y2-y1
	den := dx*dx + dy*dy
	if den <= 0.000001 {
		return math.Hypot(px-x1, py-y1)
	}
	t := ((px-x1)*dx + (py-y1)*dy) / den
	t = clamp(t, 0, 1)
	return math.Hypot(px-(x1+t*dx), py-(y1+t*dy))
}

func lerpAngle(a, b, t float64) float64 {
	d := math.Mod(b-a+math.Pi, math.Pi*2) - math.Pi
	return a + d*t
}

func parseHexColor(s string) (uint32, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) != 6 {
		return 0, false
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return 0, false
	}
	r := int((v >> 16) & 0xFF)
	g := int((v >> 8) & 0xFF)
	b := int(v & 0xFF)
	return rgb(r, g, b), true
}

func rgb(r, g, b int) uint32 { return uint32(r) | uint32(g)<<8 | uint32(b)<<16 }

func brush(c uint32) uintptr {
	if b := brushCache[c]; b != 0 {
		return b
	}
	b, _, _ := procCreateSolidBrush.Call(uintptr(c))
	brushCache[c] = b
	return b
}

func pen(c uint32, w int) uintptr {
	key := uint64(c) | uint64(uint32(w))<<32
	if p := penCache[key]; p != 0 {
		return p
	}
	p, _, _ := procCreatePen.Call(0, uintptr(w), uintptr(c))
	penCache[key] = p
	return p
}

func fill(dc uintptr, r rect, c uint32) {
	procFillRect.Call(dc, uintptr(unsafe.Pointer(&r)), brush(c))
}

func line(dc uintptr, x1, y1, x2, y2 int, c uint32, w int) {
	old, _, _ := procSelectObject.Call(dc, pen(c, w))
	procMoveToEx.Call(dc, uintptr(x1), uintptr(y1), 0)
	procLineTo.Call(dc, uintptr(x2), uintptr(y2))
	procSelectObject.Call(dc, old)
}

func circle(dc uintptr, x, y, r int, fillColor, border uint32, bw int) {
	oldBrush, _, _ := procSelectObject.Call(dc, brush(fillColor))
	oldPen, _, _ := procSelectObject.Call(dc, pen(border, bw))
	procEllipse.Call(dc, uintptr(x-r), uintptr(y-r), uintptr(x+r), uintptr(y+r))
	procSelectObject.Call(dc, oldPen)
	procSelectObject.Call(dc, oldBrush)
}

func circleOutline(dc uintptr, x, y, r int, c uint32, w int) {
	hollow, _, _ := procGetStockObject.Call(5)
	oldBrush, _, _ := procSelectObject.Call(dc, hollow)
	oldPen, _, _ := procSelectObject.Call(dc, pen(c, w))
	procEllipse.Call(dc, uintptr(x-r), uintptr(y-r), uintptr(x+r), uintptr(y+r))
	procSelectObject.Call(dc, oldPen)
	procSelectObject.Call(dc, oldBrush)
}

func polygon(dc uintptr, pts []point, fillColor, border uint32, bw int) {
	if len(pts) < 3 {
		return
	}
	oldBrush, _, _ := procSelectObject.Call(dc, brush(fillColor))
	oldPen, _, _ := procSelectObject.Call(dc, pen(border, bw))
	procPolygon.Call(dc, uintptr(unsafe.Pointer(&pts[0])), uintptr(len(pts)))
	procSelectObject.Call(dc, oldPen)
	procSelectObject.Call(dc, oldBrush)
}

func diamond(dc uintptr, x, y, r int, c uint32) {
	polygon(dc, []point{{int32(x), int32(y - r)}, {int32(x + r), int32(y)}, {int32(x), int32(y + r)}, {int32(x - r), int32(y)}}, c, c, 1)
}

func roundOutline(dc uintptr, r rect, rad int, c uint32, w int) {
	hollow, _, _ := procGetStockObject.Call(5)
	oldBrush, _, _ := procSelectObject.Call(dc, hollow)
	oldPen, _, _ := procSelectObject.Call(dc, pen(c, w))
	procRoundRect.Call(dc, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right), uintptr(r.Bottom), uintptr(rad), uintptr(rad))
	procSelectObject.Call(dc, oldPen)
	procSelectObject.Call(dc, oldBrush)
}

func drawText(dc uintptr, text string, r rect, font uintptr, color uint32, format uint32) {
	ptr, _ := syscall.UTF16PtrFromString(text)
	old, _, _ := procSelectObject.Call(dc, font)
	procSetBkMode.Call(dc, transparent)
	procSetTextColor.Call(dc, uintptr(color))
	procDrawTextW.Call(dc, uintptr(unsafe.Pointer(ptr)), ^uintptr(0), uintptr(unsafe.Pointer(&r)), uintptr(format))
	procSelectObject.Call(dc, old)
}

func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func formatTime(s float64) string {
	if s < 0 {
		s = 0
	}
	total := int(s + .5)
	return fmt.Sprintf("%02d:%02d", total/60, total%60)
}

func mixColor(a, b uint32, t float64) uint32 {
	t = clamp(t, 0, 1)
	ar, ag, ab := int(a&255), int((a>>8)&255), int((a>>16)&255)
	br, bg, bb := int(b&255), int((b>>8)&255), int((b>>16)&255)
	return rgb(int(float64(ar)+(float64(br-ar))*t), int(float64(ag)+(float64(bg-ag))*t), int(float64(ab)+(float64(bb-ab))*t))
}
