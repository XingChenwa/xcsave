# Estival Versus 原生 Go 模块 0.1.2

支持 CUSA03235 / CUSA03464 的 savedata000/savedata.dat、35 条角色记录。
支持升至 50 级或重置至 1 级、同步经验、搜索分页、撤销重做、保存备份和回读校验。
仅操作选定工作副本；清单、同槽 PSF 或游戏文件变动时拒绝覆盖。
桌面包分别提供 Windows/macOS x64/ARM64，不包含 Python/WASM 运行时。
合成数据与原版 Python 的写入字节对照、编辑接口、保存重开及并发修改拒绝测试通过。
Mac Intel 完成进程启动与空工作区检查。跨编译平台及 PS4/PS5 游戏内读取仍待实测，保持实验版。
