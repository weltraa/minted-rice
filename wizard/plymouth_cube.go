//
//  plymouth_cube.go
//  Minted Rice Wizard
//
//  Copyright © 2026 weltraa. All rights reserved.
//  Licensed under the MIT License. See LICENSE.
//

package wizard

import (
	"image"
	"math"
)

const (
	// Frames per quarter turn, including a pause with the edges aligned.
	cubeSteps      = 16
	cubeSize       = 192
	cubeBackground = 0x10 // Matches the Plymouth theme's background.
)

type cubeVector [3]float64

func (v cubeVector) turn(axis int, sine, cosine float64) cubeVector {
	a, b := (axis+1)%3, (axis+2)%3
	v[a], v[b] = cosine*v[a]-sine*v[b], sine*v[a]+cosine*v[b]
	return v
}

// Intersect an orthographic camera ray with one of the two blocks. The
// animated slice is traced in its own coordinate system. Comparing depths
// makes the inner cut faces occlude correctly even halfway through a turn.
func cubeSurface(origin, ray, lo, hi cubeVector) (float64, uint8) {
	near, far := math.Inf(-1), math.Inf(1)
	face := 0
	for axis, direction := range ray {
		if math.Abs(direction) < 1e-9 {
			if origin[axis] < lo[axis] || origin[axis] > hi[axis] {
				return math.Inf(1), cubeBackground
			}
			continue
		}
		enter, leave := (lo[axis]-origin[axis])/direction,
			(hi[axis]-origin[axis])/direction
		if enter > leave {
			enter, leave = leave, enter
		}
		if enter > near {
			near, face = enter, axis
		}
		far = min(far, leave)
		if near > far {
			return math.Inf(1), cubeBackground
		}
	}
	a, b := (face+1)%3, (face+2)%3
	x, y := origin[a]+near*ray[a], origin[b]+near*ray[b]
	// Edges sit halfway between integer centers. The dark faces hide
	// the far edges during a twist.
	const halfStroke = 0.035
	if math.Abs(x-math.Round(x)) >= 0.5-halfStroke ||
		math.Abs(y-math.Round(y)) >= 0.5-halfStroke {
		return near, 255
	}
	return near, cubeBackground
}

func cubeFrame(frame int) *image.Gray {
	axis := frame / cubeSteps
	t := min(1, float64(frame%cubeSteps)/float64(cubeSteps-4))
	angle := t * t * (3 - 2*t) * math.Pi / 2
	if axis == 2 {
		angle = -angle
	}
	sine, cosine := math.Sincos(angle)
	ray := cubeVector{-.48, -.48, -.7343}
	rotatedRay := ray.turn(axis, -sine, cosine)
	lo, hi := cubeVector{-1.5, -1.5, -1.5}, cubeVector{1.5, 1.5, 1.5}
	fixedHi, sliceLo := hi, lo
	fixedHi[axis], sliceLo[axis] = .5, .5

	// Subpixel samples per axis smooth the narrow contours.
	const samples = 4
	img := image.NewGray(image.Rect(0, 0, cubeSize, cubeSize))
	for y := range cubeSize {
		for x := range cubeSize {
			sum := 0
			for sample := range samples * samples {
				u := (float64(x-cubeSize/2) +
					(float64(sample%samples)+.5)/samples) /
					32
				v := (float64(cubeSize/2-y) -
					(float64(sample/samples)+.5)/samples) /
					32
				origin := cubeVector{
					.837*u - .263*v,
					.878 * v,
					-.547*u - .402*v,
				}
				fixedDepth, value := cubeSurface(
					origin, ray, lo, fixedHi,
				)
				movingDepth, movingValue := cubeSurface(
					origin.turn(axis, -sine, cosine),
					rotatedRay, sliceLo, hi,
				)
				if movingDepth < fixedDepth {
					value = movingValue
				}
				sum += int(value)
			}
			img.Pix[y*img.Stride+x] = uint8(
				sum / (samples * samples),
			)
		}
	}
	return img
}
