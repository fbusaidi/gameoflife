#include "textflag.h"

TEXT ·countAliveNeighbourRowsSIMD(SB), NOSPLIT, $0-48

	MOVQ         upper+0(FP), AX
	MOVQ         middle+8(FP), BX
	MOVQ         lower+16(FP), CX
	MOVQ         output+24(FP), DX
	MOVQ         changemask+32(FP), R13
	MOVQ         width+40(FP), R8
	MOVQ         $1, R9
	MOVQ         $2, R10
	MOVD         R10, X8
	VPBROADCASTB X8, Y8
	MOVQ         $3, R10
	MOVD         R10, X9
	VPBROADCASTB X9, Y9
	MOVQ         $1, R10
	MOVD         R10, X10
	VPBROADCASTB X10, Y10

loop:
	MOVQ    R9, R10
	ADDQ    $32, R10
	CMPQ    R10, R8
	JGE     rest
	VMOVDQU -1(AX)(R9*1), Y0
	VMOVDQU (AX)(R9*1), Y1
	VMOVDQU 1(AX)(R9*1), Y2

	VMOVDQU -1(BX)(R9*1), Y3
	VMOVDQU 1(BX)(R9*1), Y4

	VMOVDQU -1(CX)(R9*1), Y5
	VMOVDQU (CX)(R9*1), Y6
	VMOVDQU 1(CX)(R9*1), Y7

	VPADDB   Y1, Y0, Y0
	VPADDB   Y2, Y0, Y0
	VPADDB   Y3, Y0, Y0
	VPADDB   Y4, Y0, Y0
	VPADDB   Y5, Y0, Y0
	VPADDB   Y6, Y0, Y0
	VPADDB   Y7, Y0, Y0
	VPCMPEQB Y8, Y0, Y11
	VPAND    Y10, Y11, Y11
	VMOVDQU  (BX)(R9*1), Y1
	VPAND    Y11, Y1, Y11
	VPCMPEQB Y9, Y0, Y12
	VPAND    Y10, Y12, Y12
	VPOR     Y12, Y11, Y0
	VPXOR    Y1, Y0, Y11
	VMOVDQU  Y11, (R13)(R9*1)
	VMOVDQU  Y0, (DX)(R9*1)

	ADDQ $32, R9
	JMP  loop

rest:
	MOVQ R9, R10
	ADDQ $1, R10
	CMPQ R10, R8
	JGE  zae

	XORQ R11, R11

	MOVBLZX -1(AX)(R9*1), R12
	ADDQ    R12, R11

	MOVBLZX (AX)(R9*1), R12
	ADDQ    R12, R11

	MOVBLZX 1(AX)(R9*1), R12
	ADDQ    R12, R11

	MOVBLZX -1(BX)(R9*1), R12
	ADDQ    R12, R11

	MOVBLZX 1(BX)(R9*1), R12
	ADDQ    R12, R11

	MOVBLZX -1(CX)(R9*1), R12
	ADDQ    R12, R11

	MOVBLZX (CX)(R9*1), R12
	ADDQ    R12, R11

	MOVBLZX 1(CX)(R9*1), R12
	ADDQ    R12, R11

	CMPQ R11, $3
	JEQ  alive

	CMPQ R11, $2
	JNE  dead

	MOVB (BX)(R9*1), R12
	MOVB R12, (DX)(R9*1)
	JMP  continue

alive:
	MOVB $1, (DX)(R9*1)
	JMP  continue

dead:
	MOVB $0, (DX)(R9*1)

continue:
	MOVBLZX (BX)(R9*1), R11
	MOVBLZX (DX)(R9*1), R12
	XORQ    R12, R11
	MOVB    R11, (R13)(R9*1)
	ADDQ    $1, R9
	JMP     rest

zae:
	MOVQ R8, R9
	SUBQ $1, R9

	XORQ R11, R11

	MOVBLZX (AX)(R9*1), R12
	ADDQ    R12, R11
	MOVBLZX (AX), R12
	ADDQ    R12, R11
	MOVBLZX 1(AX), R12
	ADDQ    R12, R11

	MOVBLZX (BX)(R9*1), R12
	ADDQ    R12, R11
	MOVBLZX 1(BX), R12
	ADDQ    R12, R11

	MOVBLZX (CX)(R9*1), R12
	ADDQ    R12, R11
	MOVBLZX (CX), R12
	ADDQ    R12, R11
	MOVBLZX 1(CX), R12
	ADDQ    R12, R11

	CMPQ R11, $3
	JEQ  left_alive

	CMPQ R11, $2
	JEQ  left_preserve

left_dead:
	MOVB $0, (DX)
	JMP  left_continue

left_alive:
	MOVB $1, (DX)
	JMP  left_continue

left_preserve:
	MOVBLZX (BX), R12
	MOVB    R12, (DX)

left_continue:
	MOVBLZX (BX), R11
	MOVBLZX (DX), R12
	XORQ    R12, R11
	MOVB    R11, (R13)

	MOVQ R9, R10
	SUBQ $1, R10

	XORQ R11, R11

	MOVBLZX (AX)(R10*1), R12
	ADDQ    R12, R11
	MOVBLZX (AX)(R9*1), R12
	ADDQ    R12, R11
	MOVBLZX (AX), R12
	ADDQ    R12, R11

	MOVBLZX (BX)(R10*1), R12
	ADDQ    R12, R11
	MOVBLZX (BX), R12
	ADDQ    R12, R11

	MOVBLZX (CX)(R10*1), R12
	ADDQ    R12, R11
	MOVBLZX (CX)(R9*1), R12
	ADDQ    R12, R11
	MOVBLZX (CX), R12
	ADDQ    R12, R11

	CMPQ R11, $3
	JEQ  right_alive

	CMPQ R11, $2
	JEQ  right_preserve

right_dead:
	MOVB $0, (DX)(R9*1)
	JMP  right_continue

right_alive:
	MOVB $1, (DX)(R9*1)
	JMP  right_continue

right_preserve:
	MOVBLZX (BX)(R9*1), R12
	MOVB    R12, (DX)(R9*1)

right_continue:
	MOVBLZX (BX)(R9*1), R11
	MOVBLZX (DX)(R9*1), R12
	XORQ    R12, R11
	MOVB    R11, (R13)(R9*1)

	VZEROUPPER
	RET
