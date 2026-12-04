# Kiểm adapter MAC (A4): DW 8 → tp_mac_pg292, DW 32 → tp_mac_pg211. Cần verilator >= 5.0.
ROOT  := $(abspath ../../..)
CORE  := $(ROOT)/hw/rtl/core
RTL   := $(CORE)/tp_mac_if.sv $(CORE)/tp_cdc.sv $(CORE)/tp_mac_axis_bridge.sv \
         $(ROOT)/hw/rtl/mac_pg292/tp_mac_pg292.sv $(ROOT)/hw/rtl/mac_pg211/tp_mac_pg211.sv
SRCS  := $(RTL) $(CORE)/tp_mac_model.sv tb_mac_adapter.sv
VFLAGS := --binary --timing --timescale 1ns/1ps -j 0 -Wno-fatal -Wno-lint -Wno-style -Wno-INITIALDLY -Wno-TIMESCALEMOD --top-module tb_mac_adapter
LINT  := verilator --lint-only -Wall -Wno-UNUSEDPARAM --timing

.PHONY: all lint test clean
all: lint test

lint:
	$(LINT) -GDW=8  --top-module tp_mac_pg292 $(RTL)
	$(LINT) -GDW=32 --top-module tp_mac_pg211 $(RTL)
	$(LINT) -GDW=32 --top-module tp_mac_axis_bridge $(RTL)

build/dw%/Vtb_mac_adapter: $(SRCS)
	mkdir -p build/dw$* && verilator $(VFLAGS) -GDW=$* -Mdir build/dw$* $(SRCS) >/dev/null

test: build/dw8/Vtb_mac_adapter build/dw32/Vtb_mac_adapter
	./build/dw8/Vtb_mac_adapter
	./build/dw32/Vtb_mac_adapter

clean:
	rm -rf build
