# Kiểm các khối tích hợp của A4 (timebase, CDC, freqmeter, trial, regs, port, top). Cần verilator >= 5.0.
ROOT  := $(abspath ../../..)
CORE  := $(ROOT)/hw/rtl/core
VFLAGS := --binary --timing --timescale 1ns/1ps -j 0 -Wno-fatal -Wno-lint -Wno-style -Wno-INITIALDLY -Wno-TIMESCALEMOD

TRIAL_SRCS := $(addprefix $(CORE)/,tp_cdc.sv tp_timebase.sv tp_freqmeter.sv tp_trial.sv tp_trial_port.sv) tb_trial.sv

.PHONY: all lint test clean
all: lint test

lint:
	cd $(CORE) && for t in tp_timebase tp_freqmeter tp_trial tp_trial_port; do \
	  verilator --lint-only -Wall --top-module $$t tp_cdc.sv tp_timebase.sv tp_freqmeter.sv tp_trial.sv tp_trial_port.sv || exit 1; done

build/trial/Vtb_trial: $(TRIAL_SRCS)
	mkdir -p build/trial && verilator $(VFLAGS) --top-module tb_trial -Mdir build/trial $(TRIAL_SRCS) >/dev/null

test: build/trial/Vtb_trial
	./build/trial/Vtb_trial

clean:
	rm -rf build
