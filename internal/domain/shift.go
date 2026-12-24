package domain

// Shift says how the view moved from one picture to the next.
type Shift struct {
	// Right and Down are parts of the width and height of the picture, as the camera stored it.
	Right, Down float64
	// Match tells how sure this is. Pictures of different scenes seldom reach 5, and those of the same
	// scene seldom stay below it.
	Match float64
}
