# tp_cdc_gray.xdc — ràng buộc CDC cho MỌI instance của tp_cdc_gray (A4).
# Nạp:  read_xdc -ref tp_cdc_gray hw/rtl/core/tp_cdc_gray.xdc
# Bus mã Gray qua xpm_cdc_array_single: XPM chỉ cắt đường từng bit; cần thêm set_bus_skew để các bit tới trong cùng
# một chu kỳ đích (nếu không, giá trị đọc được có thể lệch hơn 1 bước) và set_max_delay -datapath_only.
# CHƯA KIỂM BẰNG VIVADO; kiểm bằng report_bus_skew và report_cdc khi build.
set tp_src_per [get_property PERIOD [get_clocks -of_objects [get_ports src_clk]]]
set tp_dst_per [get_property PERIOD [get_clocks -of_objects [get_ports dst_clk]]]
set tp_min_per [expr {min($tp_src_per, $tp_dst_per)}]
set tp_gray_dst [get_cells -hierarchical -filter {NAME =~ u_sync/* && IS_SEQUENTIAL}]
set_max_delay -datapath_only -from [get_cells {src_gray_reg[*]}] -to $tp_gray_dst $tp_src_per
set_bus_skew -from [get_cells {src_gray_reg[*]}] -to $tp_gray_dst $tp_min_per
