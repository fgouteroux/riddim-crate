package win

// Place is where a window is on the screen.
type Place struct {
	X int32 `json:"x"`
	Y int32 `json:"y"`
	W int32 `json:"w"`
	H int32 `json:"h"`
}

// miniPlace returns where to put the small window: where the user left it if
// that is still on the screen, or else at the bottom right.
func miniPlace(want, screen Place) Place {
	if want.W >= 200 && want.H >= 120 && want.W <= screen.W && want.H <= screen.H &&
		want.X+want.W > screen.X+60 && want.X < screen.X+screen.W-60 && want.Y >= screen.Y-10 && want.Y < screen.Y+screen.H-60 {
		return want
	}
	p := Place{W: 380, H: 360}
	p.X, p.Y = screen.X+screen.W-p.W-20, screen.Y+screen.H-p.H-70
	return p
}
