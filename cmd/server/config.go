package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
)

const defaultAddress = "127.0.0.1:19081"

type config struct {
	Address   string
	DataDir   string
	SelfCheck bool
}

func resolveAddress(flagAddress string) (string, error) {
	address := strings.TrimSpace(flagAddress)
	if address == "" {
		if portText := strings.TrimSpace(os.Getenv("PORT")); portText != "" {
			port, err := strconv.Atoi(portText)
			if err != nil || port < 1 || port > 65535 {
				return "", errors.New("PORT 必须是 1 到 65535 之间的端口号")
			}
			address = net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
		} else {
			address = defaultAddress
		}
	}
	host, portText, err := net.SplitHostPort(address)
	if err != nil {
		return "", fmt.Errorf("监听地址格式无效: %w", err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return "", errors.New("监听端口必须是 1 到 65535 之间的数值")
	}
	ip := net.ParseIP(host)
	if host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return "", errors.New("监听地址必须使用回环主机，避免意外暴露实验室数据")
	}
	return address, nil
}
