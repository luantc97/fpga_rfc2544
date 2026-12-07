# tp_cdc_bus.xdc — ràng buộc CDC cho MỌI instance của tp_cdc_bus (A4).
# Nạp kiểu ràng buộc theo module:  read_xdc -ref tp_cdc_bus hw/rtl/core/tp_cdc_bus.xdc  (hoặc SCOPED_TO_REF trong BD).
# Đường dữ liệu u_hold → dst_data: u_hold giữ yên từ trước khi req đổi tới khi ack về, nên chỉ cần giới hạn trễ
# (≤ 1 chu kỳ clock đích) để dữ liệu tới trước bit req đã qua 2 tầng đồng bộ. Bit req/ack đi qua xpm_cdc_single
# (TP_XPM) có ràng buộc riêng của XPM.
# CHƯA KIỂM BẰNG VIVADO (không có Vivado trong môi trường A4); kiểm bằng report_cdc / report_exceptions khi build.
set tp_dst_clk [get_clocks -of_objects [get_ports dst_clk]]
set tp_dst_per [get_property PERIOD $tp_dst_clk]
set_max_delay -datapath_only -from [get_cells {u_hold_reg[*]}] -to [get_cells {dst_data_reg[*]}] $tp_dst_per
