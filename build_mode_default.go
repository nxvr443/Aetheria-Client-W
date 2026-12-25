//go:build !debug

package main

const isDebugEdition = false

func windowOptionsForEdition() (title string, width, height, minW, minH, maxW, maxH int, disableResize bool) {
	return "Aetheria", 380, 590, 380, 590, 0, 0, false
}
