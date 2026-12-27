//go:build am335x || bcm2711 || bcm2836 || bcm2837

package main

/*
#include <stdint.h>

typedef float    f32x4 __attribute__((vector_size(16)));
typedef int32_t  i32x4 __attribute__((vector_size(16)));
typedef uint64_t u64x2 __attribute__((vector_size(16)));

// Two vectors at a time hide the latency of the NEON instructions. An escaped
// point never compares as inside again, so its count stops.
static void escape_row(int32_t *out, int n, double x0, double scale, float ci, int max) {
	const f32x4 four = {4, 4, 4, 4};
	for (int px = 0; px < n; px += 8) {
		f32x4 cra, crb;
		for (int i = 0; i < 4; i++) {
			cra[i] = x0 + (px + i) * scale;
			crb[i] = x0 + (px + 4 + i) * scale;
		}
		f32x4 zra = {0}, zia = {0}, zrb = {0}, zib = {0};
		i32x4 na = {0}, nb = {0};
		for (int it = 0; it < max; it += 8) {
			i32x4 ina, inb;
			for (int k = 0; k < 8; k++) {
				f32x4 zra2 = zra * zra, zrb2 = zrb * zrb;
				f32x4 zia2 = zia * zia, zib2 = zib * zib;
				ina = zra2 + zia2 <= four;
				inb = zrb2 + zib2 <= four;
				na -= ina;
				nb -= inb;
				f32x4 pa = zra * zia, pb = zrb * zib;
				zra = zra2 - zia2 + cra;
				zrb = zrb2 - zib2 + crb;
				zia = pa + pa + ci;
				zib = pb + pb + ci;
			}
			u64x2 inside = (u64x2)(ina | inb);
			if ((inside[0] | inside[1]) == 0) {
				break;
			}
		}
		for (int i = 0; i < 4; i++) {
			out[px + i] = na[i];
			out[px + 4 + i] = nb[i];
		}
	}
}
*/
import "C"
import "unsafe"

// escapeRow counts the iterations of each point in a row. The length of iters
// must be a multiple of 8. The counts can be larger than maxIter.
func escapeRow(iters []int32, x0, scale, ci float64, maxIter int) {
	C.escape_row((*C.int32_t)(unsafe.Pointer(&iters[0])), C.int(len(iters)),
		C.double(x0), C.double(scale), C.float(ci), C.int(maxIter))
}
