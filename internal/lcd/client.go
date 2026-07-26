package lcd

import (
	"fmt"
	"io"
	"net"
	"time"
)

const socketTimeout = 3 * time.Second

type displayClient struct {
	conn net.Conn
	port int
}

func (client *displayClient) Connected() bool {
	return client.conn != nil
}

func (client *displayClient) Connect(port int) error {
	if client.conn != nil && client.port == port {
		return nil
	}
	client.Close()

	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), socketTimeout)
	if err != nil {
		return fmt.Errorf("连接显示服务失败: %w", err)
	}
	client.conn = conn
	client.port = port
	return nil
}

func (client *displayClient) exchange(packet []byte, expected byte) error {
	if client.conn == nil {
		return fmt.Errorf("显示服务尚未连接")
	}
	if err := client.conn.SetDeadline(time.Now().Add(socketTimeout)); err != nil {
		return err
	}
	if _, err := client.conn.Write(packet); err != nil {
		client.Close()
		return fmt.Errorf("发送显示命令失败: %w", err)
	}
	var ack [1]byte
	if _, err := io.ReadFull(client.conn, ack[:]); err != nil {
		client.Close()
		return fmt.Errorf("读取显示响应失败: %w", err)
	}
	if ack[0] != expected {
		client.Close()
		return fmt.Errorf("显示设备响应异常: 收到 0x%02x，期望 0x%02x", ack[0], expected)
	}
	return nil
}

func (client *displayClient) Select(filename string) error {
	packet, err := displayFrame(filename)
	if err != nil {
		return err
	}
	return client.exchange(packet, '0')
}

func (client *displayClient) Heartbeat() error {
	return client.exchange(heartbeatFrame, '2')
}

func (client *displayClient) Close() {
	if client.conn == nil {
		return
	}
	_ = client.conn.Close()
	client.conn = nil
	client.port = 0
}
