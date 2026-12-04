# Cosim tp_top (A4): RTL A2 + A3 + A4 so với mô hình tham chiếu, DW 8 và 32.
# Cần nguồn RTL A2 (tp_gen*) và A3 (tp_rx*) trong hw/rtl/core; nếu chưa ghép thì bỏ qua (báo rõ) hoặc dùng EXT=<thư mục>.
ROOT := $(abspath ../../..)
EXT  ?=
QUICK ?= --quick

.PHONY: all full
all:
	@if [ -n "$(EXT)" ]; then python3 $(ROOT)/hw/tb/top/run_top.py --dw 8 32 $(QUICK) --ext $(EXT); \
	elif [ -f $(ROOT)/hw/rtl/core/tp_gen.sv ] && [ -f $(ROOT)/hw/rtl/core/tp_rx.sv ]; then \
	  python3 $(ROOT)/hw/tb/top/run_top.py --dw 8 32 $(QUICK); \
	else echo "BỎ QUA cosim tp_top: chưa có nguồn A2/A3 trong hw/rtl/core (đặt EXT=<thư mục>)"; fi

full:
	$(MAKE) all QUICK=
