package main

import (
	"github.com/gdamore/tcell/v3"
	"github.com/gdamore/tcell/v3/color"

	"github.com/serguacom/pingbox/internal/render"
)

func openScreen() (tcell.Screen, error) {
	screen, err := tcell.NewScreen()
	if err != nil {
		return nil, err
	}
	if err := screen.Init(); err != nil {
		return nil, err
	}
	return screen, nil
}

// frameSink renders each frame at the size that the screen has at that time.
func frameSink(screen tcell.Screen) func(render.Input) {
	red := tcell.StyleDefault.Foreground(color.Red)
	return func(in render.Input) {
		in.Width, in.Height = screen.Size()
		for y, row := range render.Frame(in) {
			for x, c := range row {
				style := tcell.StyleDefault
				if c.Red {
					style = red
				}
				screen.SetContent(x, y, c.Rune, nil, style)
			}
		}
		screen.Show()
	}
}
