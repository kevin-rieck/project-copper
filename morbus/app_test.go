package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"morbus/backend/engine"

	"github.com/simonvetter/modbus"
)

type appTestModbusHandler struct{}

func (h *appTestModbusHandler) HandleCoils(req *modbus.CoilsRequest) ([]bool, error) {
	return make([]bool, req.Quantity), nil
}

func (h *appTestModbusHandler) HandleDiscreteInputs(req *modbus.DiscreteInputsRequest) ([]bool, error) {
	return make([]bool, req.Quantity), nil
}

func (h *appTestModbusHandler) HandleHoldingRegisters(req *modbus.HoldingRegistersRequest) ([]uint16, error) {
	return make([]uint16, req.Quantity), nil
}

func (h *appTestModbusHandler) HandleInputRegisters(req *modbus.InputRegistersRequest) ([]uint16, error) {
	return make([]uint16, req.Quantity), nil
}

func startAppTestServer(t *testing.T, uri string) *modbus.ModbusServer {
	t.Helper()

	server, err := modbus.NewServer(&modbus.ServerConfiguration{
		URL:        uri,
		Timeout:    10 * time.Second,
		MaxClients: 5,
	}, &appTestModbusHandler{})
	if err != nil {
		t.Fatalf("NewServer failed: %v", err)
	}
	if err := server.Start(); err != nil {
		t.Fatalf("server.Start failed: %v", err)
	}
	t.Cleanup(func() { _ = server.Stop() })
	return server
}

func TestAppEngineDelegation(t *testing.T) {
	uri := "tcp://127.0.0.1:55601"
	startAppTestServer(t, uri)

	app := NewApp()
	app.startup(context.Background())

	err := app.AddConnection("conn1", uri)
	if err != nil {
		t.Fatalf("AddConnection failed: %v", err)
	}

	// Verify delegation occurred by ensuring no crash and error is nil
	// Since engine encapsulates its state, we just check if it propagates correctly
	err = app.AddDevice("dev1", "conn1", 1)
	if err != nil {
		t.Fatalf("AddDevice failed: %v", err)
	}
}

func TestAppAddDeviceWithDefaults(t *testing.T) {
	uri := "tcp://127.0.0.1:55602"
	startAppTestServer(t, uri)

	app := NewApp()
	app.startup(context.Background())
	defer app.Engine.StopPolling()

	err := app.AddDeviceWithDefaults(uri, 1)
	if err != nil {
		t.Fatalf("AddDeviceWithDefaults failed: %v", err)
	}

	// URI acts as the connection ID
	dev, err := app.GetDeviceConfig(uri + "_1")
	if err != nil {
		t.Fatalf("Failed to retrieve device: %v", err)
	}

	if dev.ConnID != uri {
		t.Errorf("Expected ConnID %s, got %s", uri, dev.ConnID)
	}

	if len(dev.Groups) != 4 {
		t.Fatalf("Expected 4 register groups, got %d", len(dev.Groups))
	}

	if dev.ByteOrder != engine.DefaultByteOrder {
		t.Fatalf("Expected default byte order %s, got %s", engine.DefaultByteOrder, dev.ByteOrder)
	}

	expectedGroups := map[string]engine.ModbusTableType{
		"Holding Registers": engine.TableHoldingRegister,
		"Input Registers":   engine.TableInputRegister,
		"Coils":             engine.TableCoil,
		"Discrete Inputs":   engine.TableDiscreteInput,
	}
	for groupName, table := range expectedGroups {
		var group *engine.RegisterGroup
		for _, candidate := range dev.Groups {
			if candidate.Name == groupName {
				group = candidate
				break
			}
		}
		if group == nil {
			t.Fatalf("Expected group %q not found in %+v", groupName, dev.Groups)
		}
		if group.ID == "" || group.ID == group.Name {
			t.Errorf("Expected group %q to have hidden generated identity, got %q", groupName, group.ID)
		}
		if group.ModbusTable != table {
			t.Errorf("Expected group %q table %v, got %v", groupName, table, group.ModbusTable)
		}
		if len(group.Definitions) != 0 {
			t.Fatalf("Expected group %q to start empty, got %d definitions", groupName, len(group.Definitions))
		}
	}
}

func TestAppSaveConfigReturnsNotSavedWhenTheFileDialogIsCancelled(t *testing.T) {
	app := NewApp()
	app.startup(context.Background())
	app.saveFileDialog = func() (string, error) {
		return "", nil
	}

	result, err := app.SaveConfig()
	if err != nil {
		t.Fatalf("SaveConfig failed: %v", err)
	}
	if result == nil || result.Saved {
		t.Fatalf("expected cancelled save to return Saved=false, got %+v", result)
	}
}

func TestAppSaveConfigPromptsForAJsonFileAndWritesTheCurrentProject(t *testing.T) {
	uri := "tcp://127.0.0.1:55604"
	startAppTestServer(t, uri)

	targetPath := filepath.Join(t.TempDir(), "project.morbus.json")
	app := NewApp()
	app.startup(context.Background())
	app.saveFileDialog = func() (string, error) {
		return targetPath, nil
	}
	defer app.Engine.StopPolling()

	if err := app.AddDeviceWithDefaults(uri, 7); err != nil {
		t.Fatalf("AddDeviceWithDefaults failed: %v", err)
	}

	result, err := app.SaveConfig()
	if err != nil {
		t.Fatalf("SaveConfig failed: %v", err)
	}
	if result == nil || !result.Saved {
		t.Fatalf("expected completed save to return Saved=true, got %+v", result)
	}

	data, err := os.ReadFile(targetPath)
	if err != nil {
		t.Fatalf("expected config file to be written: %v", err)
	}

	var cfg engine.Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("saved config is not valid JSON config: %v", err)
	}
	if len(cfg.Connections) != 1 || cfg.Connections[0].URI != uri {
		t.Fatalf("expected saved connection %q, got %+v", uri, cfg.Connections)
	}
	if len(cfg.Devices) != 1 || cfg.Devices[0].ID != uri+"_7" {
		t.Fatalf("expected saved device %q, got %+v", uri+"_7", cfg.Devices)
	}
}

func TestAppLoadConfigPromptsForAJsonFileReplacesProjectAndReturnsTheActiveDevice(t *testing.T) {
	oldURI := "tcp://127.0.0.1:55605"
	newURI := "tcp://127.0.0.1:55606"
	startAppTestServer(t, oldURI)
	startAppTestServer(t, newURI)

	newProject := engine.NewEngine()
	if err := newProject.AddConnection("new_conn", newURI); err != nil {
		t.Fatalf("Failed to add new connection: %v", err)
	}
	if err := newProject.AddDevice("loaded_device", "new_conn", 3); err != nil {
		t.Fatalf("Failed to add loaded device: %v", err)
	}
	if err := newProject.AddRegisterGroup("loaded_device", "holding_regs", engine.TableHoldingRegister); err != nil {
		t.Fatalf("Failed to add group: %v", err)
	}

	configPath := filepath.Join(t.TempDir(), "project.morbus.json")
	if err := newProject.SaveConfig(configPath); err != nil {
		t.Fatalf("Failed to save project fixture: %v", err)
	}

	app := NewApp()
	app.startup(context.Background())
	app.loadFileDialog = func() (string, error) {
		return configPath, nil
	}
	defer app.Engine.StopPolling()

	if err := app.AddDeviceWithDefaults(oldURI, 1); err != nil {
		t.Fatalf("AddDeviceWithDefaults failed: %v", err)
	}
	polledDevices := make(chan string, 10)
	app.Engine.OnData = func(deviceID string, _ map[string]map[string]engine.PollResult) {
		polledDevices <- deviceID
	}

	loaded, err := app.LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}

	if loaded.ActiveDeviceID != "loaded_device" {
		t.Fatalf("expected loaded_device to become active, got %+v", loaded)
	}
	if _, err := app.GetDeviceConfig(oldURI + "_1"); err == nil {
		t.Fatalf("expected previous project device to be removed")
	}
	if _, err := app.GetDeviceConfig("loaded_device"); err != nil {
		t.Fatalf("expected loaded device to be available: %v", err)
	}
	if _, err := app.Engine.PollDevice("loaded_device"); err != nil {
		t.Fatalf("expected loaded device to be pollable: %v", err)
	}

	deadline := time.After(2 * time.Second)
	for {
		select {
		case deviceID := <-polledDevices:
			if deviceID == "loaded_device" {
				return
			}
		case <-deadline:
			t.Fatalf("expected polling to restart for loaded_device after loading config")
		}
	}
}

func TestAppAddDeviceWithDefaultsReuseConnection(t *testing.T) {
	uri := "tcp://127.0.0.1:55603"
	startAppTestServer(t, uri)

	app := NewApp()
	app.startup(context.Background())
	defer app.Engine.StopPolling()

	if err := app.AddDeviceWithDefaults(uri, 1); err != nil {
		t.Fatalf("First AddDeviceWithDefaults failed: %v", err)
	}

	// Keep reference to the old client
	conn1, _ := app.Engine.GetConnection(uri)

	// Add second device with same URI
	err := app.AddDeviceWithDefaults(uri, 2)
	if err != nil {
		t.Fatalf("Second AddDeviceWithDefaults failed: %v", err)
	}

	conn2, _ := app.Engine.GetConnection(uri)

	if conn1 != conn2 {
		t.Errorf("Expected Connection to be reused, but a new one was created")
	}

	_, err = app.GetDeviceConfig(uri + "_2")
	if err != nil {
		t.Fatalf("Second device not created: %v", err)
	}
}
