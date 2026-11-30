package main

import (
	"slices"
	"testing"
)

func TestLayout(t *testing.T) {
	never := func(string) bool { return false }

	for _, testCase := range []struct {
		clusters []string
		names    []string
		clients  []string
	}{
		{
			[]string{"nats"},
			[]string{"n1", "n2", "n3"},
			[]string{"0.0.0.0:4222", "0.0.0.0:4223", "0.0.0.0:4224"},
		},
		{
			[]string{"c1", "c2", "c3"},
			[]string{"c1n1", "c1n2", "c1n3", "c2n1", "c2n2", "c2n3", "c3n1", "c3n2", "c3n3"},
			[]string{"0.0.0.0:4222", "127.0.0.1:5223", "127.0.0.1:5224", "0.0.0.0:4223", "127.0.0.1:5226", "127.0.0.1:5227", "0.0.0.0:4224", "127.0.0.1:5229", "127.0.0.1:5230"},
		},
	} {
		nodes := layout(testCase.clusters, never)

		var names, clients, monitors []string
		for _, node := range nodes {
			names, clients, monitors = append(names, node.name), append(clients, node.client), append(monitors, node.monitor)
		}

		if !slices.Equal(names, testCase.names) || !slices.Equal(clients, testCase.clients) {
			t.Errorf("layout(%v) = %v %v, expected %v %v", testCase.clusters, names, clients, testCase.names, testCase.clients)
		}

		if monitors[0] != "0.0.0.0:8222" || monitors[1] != "127.0.0.1:8223" {
			t.Errorf("layout(%v) monitors = %v, expected only the first node published", testCase.clusters, monitors)
		}
	}
}

func TestConfig(t *testing.T) {
	nodes := layout([]string{"c1", "c2", "c3"}, func(cluster string) bool { return cluster == "c3" })

	first := nodes[0].config(nodes)
	if !slices.Equal(first.Cluster.Routes, []string{"nats-route://127.0.0.1:6223", "nats-route://127.0.0.1:6224"}) || !first.Cluster.NoAdvertise {
		t.Errorf("c1n1 cluster = %+v", first.Cluster)
	}

	if first.Gateway == nil || first.Gateway.PingInterval != "2s" || first.Gateway.PingMax != 3 || len(first.Gateway.Gateways) != 2 || first.Gateway.Gateways[1].Name != "c3" ||
		!slices.Equal(first.Gateway.Gateways[1].URLs, []string{"nats://127.0.0.1:7228", "nats://127.0.0.1:7229", "nats://127.0.0.1:7230"}) {
		t.Errorf("c1n1 gateway = %+v", first.Gateway)
	}

	if first.JetStream != nil {
		t.Error("c1n1 has JetStream, expected it in c3 only")
	}

	if second := nodes[3].config(nodes); second.Gateway == nil || len(second.Gateway.Gateways) != 1 || second.Gateway.Gateways[0].Name != "c3" {
		t.Errorf("c2n1 gateway = %+v, expected only c3", second.Gateway)
	}

	last := nodes[8].config(nodes)
	if last.JetStream == nil || last.JetStream.StoreDir != "/tmp/nats/c3n3" {
		t.Errorf("c3n3 jetstream = %+v", last.JetStream)
	}

	if last.Gateway == nil || last.Gateway.Gateways == nil || len(last.Gateway.Gateways) != 0 || !slices.Equal(last.listeners(), []string{"127.0.0.1:6230", "127.0.0.1:7230"}) {
		t.Errorf("c3n3 gateway = %+v, expected an empty gateway list and route and gateway listeners", last.Gateway)
	}

	single := layout([]string{"nats"}, func(string) bool { return false })
	if config := single[0].config(single); config.Gateway != nil || len(config.Cluster.Routes) != 2 || !slices.Equal(config.listeners(), []string{"127.0.0.1:6222"}) {
		t.Errorf("n1 config = %+v, expected two routes and no gateway", config)
	}
}
