package main

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"
)

type sensorBusFixture struct {
	responses [][]byte
	commands  [][]byte
}

func (f *sensorBusFixture) Write(p []byte) (int, error) {
	f.commands = append(f.commands, bytes.Clone(p))
	return len(p), nil
}

func (f *sensorBusFixture) Read(p []byte) (int, error) {
	n := copy(p, f.responses[0])
	f.responses = f.responses[1:]
	return n, nil
}

func TestBH1750AdaptiveRead(t *testing.T) {
	device := &sensorBusFixture{responses: [][]byte{{0, 10}, {0x01, 0x20}}}
	got, err := readBH1750(context.Background(), device)
	want := 288.0 / 1.2 * 69 / 254 / 2
	if err != nil || math.Abs(got-want) > 1e-8 {
		t.Fatalf("light = %g (%v), want %g", got, err, want)
	}
	commands := [][]byte{{0x01}, {0x40}, {0x7f}, {0x23}, {0x01}, {0x47}, {0x7e}, {0x21}}
	if !reflect.DeepEqual(device.commands, commands) {
		t.Fatalf("commands = %x, want %x", device.commands, commands)
	}
}

func TestSHT30MeasurementAndCRC(t *testing.T) {
	if crc := shtCRC([]byte{0xbe, 0xef}, 0xff); crc != 0x92 {
		t.Fatalf("CRC of BEEF = %02x, want 92", crc)
	}
	response := []byte{0x66, 0x66, 0, 0x80, 0x00, 0}
	response[2], response[5] = shtCRC(response[:2], 0xff), shtCRC(response[3:5], 0xff)
	device := &sensorBusFixture{responses: [][]byte{response}}
	temp, humidity, err := readSHT30(context.Background(), device)
	if err != nil || temp != 25 || math.Abs(humidity-50) > .01 {
		t.Fatalf("temperature %g humidity %g error %v", temp, humidity, err)
	}
	if !reflect.DeepEqual(device.commands, [][]byte{{0x24, 0x00}}) {
		t.Fatalf("SHT30 commands = %x", device.commands)
	}
	response[5] ^= 0x01
	device.responses = [][]byte{response}
	if _, _, err := readSHT30(context.Background(), device); err == nil {
		t.Fatal("accepted a corrupted humidity sample")
	}
}

func TestSHT2xMeasurementAndCRC(t *testing.T) {
	// Known frame bytes include the measurement type before checksum validation.
	temperature := []byte{0x68, 0x3a &^ 0x02, 0}
	humidity := []byte{0x72, 0xb2, 0}
	temperature[2], humidity[2] = shtCRC(temperature[:2], 0), shtCRC(humidity[:2], 0)
	device := &sensorBusFixture{responses: [][]byte{temperature, humidity}}
	temp, rh, err := readSHT2x(context.Background(), device)
	if err != nil || math.Abs(temp-24.685) > .01 || math.Abs(rh-50.006) > .02 {
		t.Fatalf("temperature %g humidity %g error %v", temp, rh, err)
	}
	if !reflect.DeepEqual(device.commands, [][]byte{{0xf3}, {0xf5}}) {
		t.Fatalf("SHT2x commands = %x", device.commands)
	}
	humidity[1] &^= 0x02
	humidity[2] = shtCRC(humidity[:2], 0)
	device.responses = [][]byte{temperature, humidity}
	if _, _, err := readSHT2x(context.Background(), device); err == nil {
		t.Fatal("accepted a temperature frame as relative humidity")
	}
}

func TestClimateSettingsAndEntityReadout(t *testing.T) {
	g := testGateway(t)
	conf := g.climateSensor.config
	conf.Source, conf.TestTemperature, conf.TestHumidity = "test", 22.5, 57
	conf.TemperatureFilter, conf.HumidityFilter = "return x + 1;", "return x - 2;"
	save := func(want int) {
		t.Helper()
		payload, _ := json.Marshal(conf)
		rec := httptest.NewRecorder()
		g.climateSettings(rec, httptest.NewRequest(http.MethodPut, "/api/sensors/climate", bytes.NewReader(payload)))
		if rec.Code != want {
			t.Fatalf("status %d, want %d: %s", rec.Code, want, rec.Body.String())
		}
	}
	save(http.StatusOK)
	g.sampleClimate(context.Background(), time.Now())
	for _, states := range []map[string]entity{g.snapshot()["entities"].(map[string]entity), g.nativeStates()} {
		if states[temperatureEntity].State != 23.5 || states[humidityEntity].State != float64(55) {
			t.Fatalf("temperature = %v humidity = %v", states[temperatureEntity], states[humidityEntity])
		}
	}
	reopened, err := openGateway(context.Background(), g.data, g.dist, "127.0.0.1", 0)
	if err != nil || reopened.climateSensor.config != conf {
		t.Fatalf("temperature and humidity configuration did not reload: %v", err)
	}
	conf.Source, conf.Model, conf.Address = "sensor", "sht30", "0x40"
	save(http.StatusBadRequest)
	conf.Address, conf.Bus = "0x44", 100000
	save(http.StatusOK)
	if d := g.sampleClimate(context.Background(), time.Now()); d != 10*time.Second {
		t.Fatalf("SHT30 read error did not schedule retry: %v", d)
	}
	conf.Model, conf.Address = "sht2x", "0x40"
	save(http.StatusOK)
	if got := g.nativeStates()[temperatureEntity].State; got != "unavailable" {
		t.Fatalf("published a sensor state after I²C failure: %v", got)
	}
}
