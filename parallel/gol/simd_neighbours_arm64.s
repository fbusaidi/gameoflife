#include "textflag.h"

TEXT ·countAliveNeighbourRowsSIMD(SB), NOSPLIT, $0-48

	MOVD upper+0(FP), R0
	MOVD middle+8(FP), R1
	MOVD lower+16(FP), R2
	MOVD output+24(FP), R3
	MOVD changemask+32(FP), R4
	MOVD width+40(FP), R5
	MOVD $1, R9
	MOVD $1, R6
	MOVD $2, R7
	MOVD $3, R8
	VDUP R6, V0.B16
	VDUP R7, V1.B16
	VDUP R8, V2.B16

	// R6--8 free
loop:
	ADD $16, R9, R10
	CMP R5, R10
	BGE rest

	ADD R9, R0, R6
	ADD R9, R1, R7
	ADD R9, R2, R8

	SUB  $1, R6, R13
	ADD  $1, R6, R14
	VLD1 (R13), [V3.B16]
	VLD1 (R6), [V4.B16]
	VLD1 (R14), [V5.B16]

	SUB  $1, R7, R13
	ADD  $1, R7, R14
	VLD1 (R13), [V6.B16]
	VLD1 (R14), [V7.B16]

	SUB  $1, R8, R13
	ADD  $1, R8, R14
	VLD1 (R13), [V8.B16]
	VLD1 (R8), [V9.B16]
	VLD1 (R14), [V10.B16]

	VADD V4.B16, V3.B16, V3.B16
	VADD V5.B16, V3.B16, V3.B16
	VADD V6.B16, V3.B16, V3.B16
	VADD V7.B16, V3.B16, V3.B16
	VADD V8.B16, V3.B16, V3.B16
	VADD V9.B16, V3.B16, V3.B16
	VADD V10.B16, V3.B16, V3.B16

	VCMEQ V1.B16, V3.B16, V11.B16
	VAND  V0.B16, V11.B16, V11.B16
	VLD1  (R7), [V4.B16]
	VAND  V11.B16, V4.B16, V11.B16
	VCMEQ V2.B16, V3.B16, V12.B16
	VAND  V0.B16, V12.B16, V12.B16
	VORR  V12.B16, V11.B16, V3.B16
	VEOR  V4.B16, V3.B16, V11.B16
	ADD   R9, R4, R6
	VST1  [V11.B16], (R6)
	ADD   R9, R3, R6
	VST1  [V3.B16], (R6)

	ADD $16, R9
	B   loop

rest:
	ADD $1, R9, R10
	CMP R5, R10
	BGE zae

	MOVD $0, R11
	SUB  $1, R9, R13

	MOVBU (R0)(R13), R12
	ADD   R12, R11

	MOVBU (R0)(R9), R12
	ADD   R12, R11

	MOVBU (R0)(R10), R12
	ADD   R12, R11

	MOVBU (R1)(R13), R12
	ADD   R12, R11

	MOVBU (R1)(R10), R12
	ADD   R12, R11

	MOVBU (R2)(R13), R12
	ADD   R12, R11

	MOVBU (R2)(R9), R12
	ADD   R12, R11

	MOVBU (R2)(R10), R12
	ADD   R12, R11

	CMP $3, R11
	BEQ alive

	CMP $2, R11
	BNE dead

	MOVBU (R1)(R9), R12
	MOVB  R12, (R3)(R9)
	B     continue

alive:
	MOVD $1, R12
	MOVB R12, (R3)(R9)
	B    continue

dead:
	MOVB ZR, (R3)(R9)

continue:
	MOVBU (R1)(R9), R11
	MOVBU (R3)(R9), R12
	EOR   R12, R11
	MOVB  R11, (R4)(R9)
	ADD   $1, R9
	B     rest

zae:
	SUB $1, R5, R9

	MOVD $0, R11

	MOVBU (R0)(R9), R12
	ADD   R12, R11
	MOVBU (R0), R12
	ADD   R12, R11
	MOVBU 1(R0), R12
	ADD   R12, R11

	MOVBU (R1)(R9), R12
	ADD   R12, R11
	MOVBU 1(R1), R12
	ADD   R12, R11

	MOVBU (R2)(R9), R12
	ADD   R12, R11
	MOVBU (R2), R12
	ADD   R12, R11
	MOVBU 1(R2), R12
	ADD   R12, R11

	CMP $3, R11
	BEQ left_alive

	CMP $2, R11
	BEQ left_preserve

left_dead:
	MOVB ZR, (R3)
	B    left_continue

left_alive:
	MOVD $1, R12
	MOVB R12, (R3)
	B    left_continue

left_preserve:
	MOVBU (R1), R12
	MOVB  R12, (R3)

left_continue:
	MOVBU (R1), R11
	MOVBU (R3), R12
	EOR   R12, R11
	MOVB  R11, (R4)

	SUB $1, R9, R10

	MOVD $0, R11

	MOVBU (R0)(R10), R12
	ADD   R12, R11
	MOVBU (R0)(R9), R12
	ADD   R12, R11
	MOVBU (R0), R12
	ADD   R12, R11

	MOVBU (R1)(R10), R12
	ADD   R12, R11
	MOVBU (R1), R12
	ADD   R12, R11

	MOVBU (R2)(R10), R12
	ADD   R12, R11
	MOVBU (R2)(R9), R12
	ADD   R12, R11
	MOVBU (R2), R12
	ADD   R12, R11

	CMP $3, R11
	BEQ right_alive

	CMP $2, R11
	BEQ right_preserve

right_dead:
	MOVB ZR, (R3)(R9)
	B    right_continue

right_alive:
	MOVD $1, R12
	MOVB R12, (R3)(R9)
	B    right_continue

right_preserve:
	MOVBU (R1)(R9), R12
	MOVB  R12, (R3)(R9)

right_continue:
	MOVBU (R1)(R9), R11
	MOVBU (R3)(R9), R12
	EOR   R12, R11
	MOVB  R11, (R4)(R9)

	RET
