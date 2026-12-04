# Kiểm các khối tích hợp của A4 (timebase, CDC, freqmeter, trial, regs, port, top). Cần verilator >= 5.0.
ROOT  := $(abspath ../../..)
CORE  := $(ROOT)/hw/rtl/core
VFLAGS := --binary --timing --timescale 1ns/1ps -j 0 -Wno-fatal -Wno-lint -Wno-style -Wno-INITIALDLY -Wno-TIMESCALEMOD

TRIAL_SRCS := $(addprefix $(CORE)/,tp_cdc.sv tp_timebase.sv tp_freqmeter.sv tp_trial.sv tp_trial_port.sv) tb_trial.sv
REGS_SRCS  := $(addprefix $(CORE)/,tp_regs_pkg.sv tp_regs_rw_pkg.sv tp_cdc.sv tp_timebase.sv tp_freqmeter.sv \
                tp_trial.sv tp_trial_port.sv tp_regs.sv) tb_regs.sv
LINT_SRCS  := tp_regs_pkg.sv tp_regs_rw_pkg.sv tp_cdc.sv tp_timebase.sv tp_freqmeter.sv tp_trial.sv tp_trial_port.sv \
              tp_regs.sv

.PHONY: all lint test clean
all: lint test

lint:
	cd $(CORE) && for t in tp_timebase tp_freqmeter tp_trial tp_trial_port tp_regs; do \
	  verilator --lint-only -Wall -Wno-UNUSEDPARAM --top-module $$t $(LINT_SRCS) || exit 1; done

build/trial/Vtb_trial: $(TRIAL_SRCS)
	mkdir -p build/trial && verilator $(VFLAGS) --top-module tb_trial -Mdir build/trial $(TRIAL_SRCS) >/dev/null

build/regs/Vtb_regs: $(REGS_SRCS)
	mkdir -p build/regs && verilator $(VFLAGS) --top-module tb_regs -Mdir build/regs $(REGS_SRCS) >/dev/null

test: build/trial/Vtb_trial build/regs/Vtb_regs
	./build/trial/Vtb_trial
	./build/regs/Vtb_regs

clean:
	rm -rf build
