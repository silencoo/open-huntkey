package lcd

import (
	"fmt"
	"io"
	"net"
	"testing"
)

func TestDisplayClientSelectAndHeartbeat(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	serverErr := make(chan error, 1)
	go func() {
		conn, acceptErr := listener.Accept()
		if acceptErr != nil {
			serverErr <- acceptErr
			return
		}
		defer conn.Close()

		display := make([]byte, displayFrameLen)
		if _, err := io.ReadFull(conn, display); err != nil {
			serverErr <- err
			return
		}
		want, _ := displayFrame("demo.mp4")
		if string(display) != string(want) {
			serverErr <- fmt.Errorf("display frame mismatch")
			return
		}
		if _, err := conn.Write([]byte{'0'}); err != nil {
			serverErr <- err
			return
		}

		heartbeat := make([]byte, len(heartbeatFrame))
		if _, err := io.ReadFull(conn, heartbeat); err != nil {
			serverErr <- err
			return
		}
		if string(heartbeat) != string(heartbeatFrame) {
			serverErr <- fmt.Errorf("heartbeat frame mismatch")
			return
		}
		_, err = conn.Write([]byte{'2'})
		serverErr <- err
	}()

	port := listener.Addr().(*net.TCPAddr).Port
	client := new(displayClient)
	if err := client.Connect(port); err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if err := client.Select("demo.mp4"); err != nil {
		t.Fatal(err)
	}
	if err := client.Heartbeat(); err != nil {
		t.Fatal(err)
	}
	if err := <-serverErr; err != nil {
		t.Fatal(err)
	}
}
