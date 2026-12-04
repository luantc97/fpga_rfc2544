# ooc_tx.tcl — synth + place/route out-of-context đường TX (A2): tp_gen + tp_txmux, DW = 8 và 32.
#
# Chạy (máy có Vivado, chủ dự án):
#     vivado -mode batch -source hw/syn/ooc_tx.tcl -tclargs <part> [<clk_mhz>]
# Ví dụ:
#     vivado -mode batch -source hw/syn/ooc_tx.tcl -tclargs xczu6eg-ffvb1156-2-i 156.25
#     vivado -mode batch -source hw/syn/ooc_tx.tcl -tclargs xczu19eg-ffvc1760-2-i 156.25
# Kết quả: build/ooc_tx/<part>/dw<DW>/{util.rpt,timing.rpt,summary.txt}. Gửi lại thư mục này.
# Nếu chưa có license cho chip đích, dùng một part cùng họ có trong bản Vivado miễn phí và ghi rõ là "part proxy".

set part    [lindex $argv 0]
set clk_mhz [expr {[llength $argv] > 1 ? [lindex $argv 1] : 156.25}]
set here    [file dirname [file normalize [info script]]]
set root    [file normalize "$here/../.."]
set rtl     "$root/hw/rtl/core"
set period  [format %.3f [expr {1000.0 / $clk_mhz}]]

foreach dw {8 32} {
  set out "$root/build/ooc_tx/$part/dw$dw"
  file mkdir $out
  create_project -in_memory -part $part
  read_verilog -sv [list \
    $rtl/tp_gen_pkg.sv $rtl/tp_shaper.sv $rtl/tp_gen_plan.sv $rtl/tp_gen_build.sv $rtl/tp_gen.sv \
    $rtl/tp_txmux.sv $here/tp_tx_ooc_top.sv]
  synth_design -top tp_tx_ooc_top -mode out_of_context -generic DW=$dw -flatten_hierarchy rebuilt
  create_clock -name txk_clk -period $period [get_ports clk]
  # Cổng ngoài ở OOC: coi như nối với thanh ghi cùng miền (nửa chu kỳ cho mỗi phía).
  set_input_delay  -clock txk_clk [expr {$period / 2}] [get_ports -filter {DIRECTION == IN && NAME != clk}]
  set_output_delay -clock txk_clk [expr {$period / 2}] [get_ports -filter {DIRECTION == OUT}]
  opt_design
  place_design
  route_design
  report_utilization -hierarchical -file "$out/util.rpt"
  report_timing_summary -max_paths 20 -file "$out/timing.rpt"
  set wns [get_property SLACK [get_timing_paths -max_paths 1 -setup]]
  set whs [get_property SLACK [get_timing_paths -max_paths 1 -hold]]
  set fh [open "$out/summary.txt" w]
  puts $fh "part=$part DW=$dw clk_mhz=$clk_mhz WNS=$wns WHS=$whs"
  puts $fh "LUT=[llength [get_cells -hier -filter {PRIMITIVE_GROUP == LUT}]] FF=[llength [get_cells -hier -filter {PRIMITIVE_GROUP == REGISTER}]] CARRY=[llength [get_cells -hier -filter {PRIMITIVE_GROUP == CARRY}]]"
  close $fh
  close_project
}
