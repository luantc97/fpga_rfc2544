# Kiểm tp_mac_model (A4, C3). Cần verilator >= 5.0.
ROOT  := $(abspath ../../..)
CORE  := $(ROOT)/hw/rtl/core
SRCS  := $(CORE)/tp_mac_if.sv $(CORE)/tp_mac_model.sv tb_mac_model.sv
VFLAGS := --binary --timing --timescale 1ns/1ps -j 0 -Wno-fatal -Wno-lint -Wno-style -Wno-INITIALDLY -Wno-TIMESCALEMOD --top-module tb_mac_model

.PHONY: all lint test clean
all: lint test

lint:
	verilator --lint-only -Wall -Wno-UNUSEDPARAM -Wno-BLKSEQ --timing -GDW=8  --top-module tp_mac_model $(CORE)/tp_mac_if.sv $(CORE)/tp_mac_model.sv
	verilator --lint-only -Wall -Wno-UNUSEDPARAM -Wno-BLKSEQ --timing -GDW=32 --top-module tp_mac_model $(CORE)/tp_mac_if.sv $(CORE)/tp_mac_model.sv

build/dw%/Vtb_mac_model: $(SRCS)
	mkdir -p build/dw$* && verilator $(VFLAGS) -GDW=$* -Mdir build/dw$* $(SRCS) >/dev/null

test: build/dw8/Vtb_mac_model build/dw32/Vtb_mac_model
	./build/dw8/Vtb_mac_model
	./build/dw32/Vtb_mac_model

clean:
	rm -rf build
