package main

func deviceDescription() string {
	if value := deviceStatus.Load(); value != nil {
		return value.(string)
	}
	return "正在检测可用推理设备…"
}
