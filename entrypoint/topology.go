package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
)

const (
	clientPort   = 4222
	internalPort = 5222
	routePort    = 6222
	gatewayPort  = 7222
	monitorPort  = 8222
	clusterSize  = 3
	exposed      = "0.0.0.0"
	loopback     = "127.0.0.1"
	directory    = "/tmp/nats"
)

type node struct {
	name      string
	cluster   string
	group     int
	client    string
	route     int
	gateway   int
	monitor   string
	jetstream bool
}

type config struct {
	ServerName string           `json:"server_name"`
	Listen     string           `json:"listen"`
	HTTP       string           `json:"http"`
	Cluster    clusterConfig    `json:"cluster"`
	Gateway    *gatewayConfig   `json:"gateway,omitempty"`
	JetStream  *jetStreamConfig `json:"jetstream,omitempty"`
}

type clusterConfig struct {
	Name        string   `json:"name"`
	Listen      string   `json:"listen"`
	NoAdvertise bool     `json:"no_advertise"`
	Routes      []string `json:"routes"`
}

type gatewayConfig struct {
	Name     string          `json:"name"`
	Listen   string          `json:"listen"`
	Gateways []remoteGateway `json:"gateways"`
}

type remoteGateway struct {
	Name string   `json:"name"`
	URLs []string `json:"urls"`
}

type jetStreamConfig struct {
	StoreDir string `json:"store_dir"`
}

// Every node of a single cluster, or the first node of each cluster in a supercluster, is published.
func layout(clusters []string, jetstream func(cluster string) bool) []node {
	var nodes []node
	published := 0
	for group, cluster := range clusters {
		for member := range clusterSize {
			index := len(nodes)
			client := hostPort(loopback, internalPort+index)
			if len(clusters) == 1 || member == 0 {
				client = hostPort(exposed, clientPort+published)
				published++
			}

			monitor := hostPort(loopback, monitorPort+index)
			if index == 0 {
				monitor = hostPort(exposed, monitorPort)
			}

			name := cluster + "n" + strconv.Itoa(member+1)
			if len(clusters) == 1 {
				name = "n" + strconv.Itoa(member+1)
			}

			nodes = append(nodes, node{
				name:      name,
				cluster:   cluster,
				group:     group,
				client:    client,
				route:     routePort + index,
				gateway:   gatewayPort + index,
				monitor:   monitor,
				jetstream: jetstream(cluster),
			})
		}
	}

	return nodes
}

func (node node) config(nodes []node) config {
	value := config{
		ServerName: node.name,
		Listen:     node.client,
		HTTP:       node.monitor,
		Cluster: clusterConfig{
			Name:        node.cluster,
			Listen:      hostPort(loopback, node.route),
			NoAdvertise: true,
			Routes:      []string{},
		},
	}

	gateways, supercluster := map[string][]string{}, false
	for _, peer := range nodes {
		switch {
		case peer.name == node.name:
		case peer.cluster == node.cluster:
			value.Cluster.Routes = append(value.Cluster.Routes, "nats-route://"+hostPort(loopback, peer.route))
		default:
			supercluster = true
			// A new JetStream meta group expects routes plus gateway URLs as peers, so clusters only dial
			// later ones and the last cluster learns its gateways from the inbound connections.
			if peer.group > node.group {
				gateways[peer.cluster] = append(gateways[peer.cluster], "nats://"+hostPort(loopback, peer.gateway))
			}
		}
	}

	if supercluster {
		value.Gateway = &gatewayConfig{Name: node.cluster, Listen: hostPort(loopback, node.gateway), Gateways: []remoteGateway{}}
		for _, cluster := range slices.Sorted(maps.Keys(gateways)) {
			value.Gateway.Gateways = append(value.Gateway.Gateways, remoteGateway{Name: cluster, URLs: gateways[cluster]})
		}
	}

	if node.jetstream {
		value.JetStream = &jetStreamConfig{StoreDir: filepath.Join(directory, node.name)}
	}

	return value
}

func (value config) write() (string, error) {
	content, err := json.MarshalIndent(value, "", "    ")
	if err != nil {
		return "", err
	}

	path := filepath.Join(directory, value.ServerName+".conf")

	return path, os.WriteFile(path, content, 0o644)
}

func (node node) monitorURL(path string) string {
	_, port, _ := net.SplitHostPort(node.monitor)

	return fmt.Sprintf("http://%s%s", net.JoinHostPort(loopback, port), path)
}

func (value config) listeners() []string {
	listeners := []string{value.Cluster.Listen}
	if value.Gateway != nil {
		listeners = append(listeners, value.Gateway.Listen)
	}

	return listeners
}

func hostPort(host string, port int) string {
	return net.JoinHostPort(host, strconv.Itoa(port))
}
