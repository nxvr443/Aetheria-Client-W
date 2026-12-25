//go:build debug

package main

const isDebugEdition = true

func windowOptionsForEdition() (title string, width, height, minW, minH, maxW, maxH int, disableResize bool) {
	return "Aetheria Debug Studio", 1140, 760, 940, 620, 0, 0, false
}
