//go:build bcm2835

package main

// escapeRow counts the iterations of each point in a row. The ARM1176 has no
// NEON, so this uses float64.
func escapeRow(iters []int32, x0, scale, ci float64, maxIter int) {
	for px := range iters {
		iters[px] = int32(escape(x0+float64(px)*scale, ci, maxIter))
	}
}

func escape(cr, ci float64, maxIter int) int {
	var zr, zi float64
	for n := 0; n < maxIter; n++ {
		zr2, zi2 := zr*zr, zi*zi
		if zr2+zi2 > 4 {
			return n
		}
		zr, zi = zr2-zi2+cr, 2*zr*zi+ci
	}
	return maxIter
}
