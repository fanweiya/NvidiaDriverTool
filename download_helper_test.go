package main

import "time"

// downloadOnce 在测试里用生产客户端发起一次下载尝试，便于覆盖单次尝试的行为。
func downloadOnce(address, dir string, progress ProgressCallback) (string, error) {
	client := newNvidiaClient(0)
	defer client.CloseIdleConnections()
	return downloadAttempt(client, address, dir, progress, nil, 45*time.Second, NewDownloadControl())
}
