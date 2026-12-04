# Kiểm tp_rx (A3). Cần verilator >= 5.0 và python3.
ROOT  := $(abspath ../../..)
CORE  := $(ROOT)/hw/rtl/core
SRCS  := $(addprefix $(CORE)/,tp_regs_pkg.sv tp_rx_pkg.sv tp_checker_payload.sv tp_cls.sv tp_slow_rx_buf.sv \
           tp_cls_cnt.sv tp_checker.sv tp_rx.sv)

.PHONY: all lint test clean
all: lint test

lint:
	verilator --lint-only -Wall -Wno-UNUSEDPARAM -GDW=8  --top-module tp_rx $(SRCS)
	verilator --lint-only -Wall -Wno-UNUSEDPARAM -GDW=32 --top-module tp_rx $(SRCS)

test:
	cd $(ROOT) && python3 hw/tb/rx/rx_stim.py

clean:
	rm -rf build
