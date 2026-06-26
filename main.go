package main

import (
	"encoding/json"
	"fmt"
	"html/template"
	"log"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v3/cpu"
	"github.com/shirou/gopsutil/v3/disk"
	"github.com/shirou/gopsutil/v3/host"
	"github.com/shirou/gopsutil/v3/mem"
)

type BatteryData struct {
	Percentage int
	Status     string
	Voltage    float64
	FullCap    float64
	ActualCap  float64
	HealthPct  int
}

type CoreTemp struct {
	Name string
	Temp float64
}

type StorageTemp struct {
	Name string
	Temp float64
}

type TempData struct {
	CPUCores []CoreTemp
	GPU      float64
	Storage  []StorageTemp
	System   float64
}

type UsageData struct {
	CPU  float64
	RAM  float64
	Disk float64
}

type DashboardData struct {
	Battery BatteryData
	Temp    TempData
	Usage   UsageData
}

type HistoryRecord struct {
	Timestamp int64         `json:"timestamp"`
	Data      DashboardData `json:"data"`
}

var (
	cache       DashboardData
	cacheLock   sync.RWMutex
	tempRegex   = regexp.MustCompile(`[+-]?\d+\.?\d*`)
	history     []HistoryRecord
	historyLock sync.RWMutex
)

func round1(f float64) float64 {
	return math.Round(f*10) / 10
}

func readSysfsInt(path string) int64 {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	val, _ := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64)
	return val
}

func readSysfsString(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func titleCase(s string) string {
	if s == "" {
		return ""
	}
	return strings.ToUpper(s[:1]) + strings.ToLower(s[1:])
}

func mapUpowerState(state string) string {
	state = strings.ToLower(strings.TrimSpace(state))
	state = strings.ReplaceAll(state, "-", " ")
	state = strings.ReplaceAll(state, "_", " ")
	switch state {
	case "charging":
		return "Charging"
	case "discharging", "empty":
		return "Discharging"
	case "pending charge", "not charging":
		return "Pending Charge"
	case "fully charged", "full":
		return "Full"
	default:
		return titleCase(state)
	}
}

func parseBatteryUpower() (BatteryData, error) {
	// First, find the battery device path using upower -e
	cmd := exec.Command("upower", "-e")
	out, err := cmd.Output()
	var batPath string
	if err == nil {
		lines := strings.Split(string(out), "\n")
		for _, line := range lines {
			line = strings.TrimSpace(line)
			if strings.Contains(line, "battery_") {
				batPath = line
				break
			}
		}
	}
	if batPath == "" {
		batPath = "/org/freedesktop/UPower/devices/battery_BAT1"
	}

	cmd = exec.Command("upower", "-i", batPath)
	out, err = cmd.Output()
	if err != nil {
		return BatteryData{}, err
	}

	rawData := string(out)
	if len(strings.TrimSpace(rawData)) == 0 {
		return BatteryData{}, fmt.Errorf("upower returned empty data")
	}

	var data BatteryData
	data.Status = "Unknown"

	lines := strings.Split(rawData, "\n")
	var energyFull, energyDesign float64
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, ":", 2)
		if len(parts) < 2 {
			continue
		}
		key := strings.TrimSpace(parts[0])
		valStr := strings.TrimSpace(parts[1])

		switch key {
		case "state":
			data.Status = mapUpowerState(valStr)
		case "percentage":
			valStr = strings.TrimSuffix(valStr, "%")
			valStr = strings.TrimSpace(valStr)
			p, _ := strconv.Atoi(valStr)
			data.Percentage = p
		case "voltage":
			valStr = strings.TrimSuffix(valStr, " V")
			valStr = strings.TrimSpace(valStr)
			v, _ := strconv.ParseFloat(valStr, 64)
			data.Voltage = round1(v)
		case "energy":
			valStr = strings.TrimSuffix(valStr, " Wh")
			valStr = strings.TrimSpace(valStr)
			v, _ := strconv.ParseFloat(valStr, 64)
			data.ActualCap = round1(v)
		case "energy-full":
			valStr = strings.TrimSuffix(valStr, " Wh")
			valStr = strings.TrimSpace(valStr)
			energyFull, _ = strconv.ParseFloat(valStr, 64)
			data.FullCap = round1(energyFull)
		case "energy-full-design":
			valStr = strings.TrimSuffix(valStr, " Wh")
			valStr = strings.TrimSpace(valStr)
			energyDesign, _ = strconv.ParseFloat(valStr, 64)
		}
	}

	if energyDesign > 0 {
		data.HealthPct = int((energyFull / energyDesign) * 100)
	} else if data.FullCap > 0 {
		data.HealthPct = int((data.ActualCap / data.FullCap) * 100)
	}

	return data, nil
}

func parseBattery() BatteryData {
	// Try upower first
	if data, err := parseBatteryUpower(); err == nil {
		return data
	}

	// Fallback to sysfs parsing if upower is not available
	batDir := "/sys/class/power_supply/BAT1"
	if _, err := os.Stat(batDir); os.IsNotExist(err) {
		batDir = "/sys/class/power_supply/BAT0"
	}

	if _, err := os.Stat(batDir); os.IsNotExist(err) {
		return BatteryData{Status: "Unknown"}
	}

	cap := readSysfsInt(filepath.Join(batDir, "capacity"))
	status := mapUpowerState(readSysfsString(filepath.Join(batDir, "status")))

	voltMicro := readSysfsInt(filepath.Join(batDir, "voltage_now"))
	voltage := float64(voltMicro) / 1000000.0

	fullDesignMicro := readSysfsInt(filepath.Join(batDir, "energy_full_design"))
	fullMicro := readSysfsInt(filepath.Join(batDir, "energy_full"))
	nowMicro := readSysfsInt(filepath.Join(batDir, "energy_now"))

	// Some systems use charge instead of energy
	if fullDesignMicro == 0 {
		fullDesignMicro = readSysfsInt(filepath.Join(batDir, "charge_full_design")) * voltMicro / 1000000
		fullMicro = readSysfsInt(filepath.Join(batDir, "charge_full")) * voltMicro / 1000000
		nowMicro = readSysfsInt(filepath.Join(batDir, "charge_now")) * voltMicro / 1000000
	}

	fullCap := float64(fullDesignMicro) / 1000000.0
	actualCap := float64(fullMicro) / 1000000.0
	nowCap := float64(nowMicro) / 1000000.0

	health := 0
	if fullCap > 0 {
		health = int((actualCap / fullCap) * 100)
	}

	return BatteryData{
		Percentage: int(cap),
		Status:     status,
		Voltage:    round1(voltage),
		FullCap:    round1(fullCap),
		ActualCap:  round1(nowCap),
		HealthPct:  health,
	}
}

func extractTemperature(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	parts := strings.Fields(s)
	if len(parts) == 0 {
		return 0, false
	}
	firstToken := parts[0]
	if strings.Contains(strings.ToLower(firstToken), "n/a") {
		return 0, false
	}
	match := tempRegex.FindString(firstToken)
	if match == "" {
		return 0, false
	}
	val, err := strconv.ParseFloat(match, 64)
	if err != nil {
		return 0, false
	}
	return val, true
}

func formatDriveName(section string) string {
	section = strings.ToLower(section)
	if strings.Contains(section, "nvme") {
		parts := strings.Split(section, "-")
		if len(parts) > 0 {
			return strings.ToUpper(parts[0]) // e.g. "NVME"
		}
	}
	return "NVME"
}

func parseSensorsCommand() ([]CoreTemp, float64, []StorageTemp, float64, error) {
	cmd := exec.Command("sensors")
	out, err := cmd.Output()
	if err != nil {
		return nil, 0, nil, 0, err
	}

	var cpuCores []CoreTemp
	var gpu float64
	var storage []StorageTemp
	var system float64

	lines := strings.Split(string(out), "\n")
	var currentSection string

	for _, line := range lines {
		lineTrimmed := strings.TrimSpace(line)
		if lineTrimmed == "" {
			continue
		}

		// Detect section headers
		if !strings.Contains(line, ":") && !strings.HasPrefix(strings.ToLower(lineTrimmed), "adapter:") {
			currentSection = strings.ToLower(lineTrimmed)
			continue
		}

		parts := strings.SplitN(line, ":", 2)
		if len(parts) < 2 {
			continue
		}
		label := strings.TrimSpace(parts[0])
		labelLower := strings.ToLower(label)
		valuePart := parts[1]

		tempVal, ok := extractTemperature(valuePart)
		if !ok {
			continue
		}

		tempInt := int(tempVal)
		if tempInt == 95 || tempInt == 0 {
			continue
		}

		// 1. Storage Temp (NVMe)
		if strings.Contains(currentSection, "nvme") && (strings.Contains(labelLower, "composite") || strings.Contains(labelLower, "temp1")) {
			driveName := formatDriveName(currentSection)
			// Deduplicate / format name if multiple nvmes found
			count := 0
			for _, s := range storage {
				if strings.HasPrefix(s.Name, driveName) {
					count++
				}
			}
			nameWithIndex := driveName
			if count > 0 {
				nameWithIndex = fmt.Sprintf("%s %d", driveName, count)
			} else {
				nameWithIndex = fmt.Sprintf("%s 0", driveName)
			}

			storage = append(storage, StorageTemp{
				Name: nameWithIndex,
				Temp: round1(tempVal),
			})
			continue
		}

		// 2. CPU Temperature (cores/package)
		if (strings.Contains(currentSection, "coretemp") || strings.Contains(currentSection, "k10temp") || strings.Contains(currentSection, "cpu")) &&
			(strings.Contains(labelLower, "core") || strings.Contains(labelLower, "package") || strings.Contains(labelLower, "temp1") || strings.Contains(labelLower, "tctl")) {
			name := label
			if strings.Contains(labelLower, "package") {
				name = "CPU Package"
			} else if strings.Contains(labelLower, "tctl") {
				name = "CPU Tctl"
			}
			cpuCores = append(cpuCores, CoreTemp{
				Name: name,
				Temp: round1(tempVal),
			})
			continue
		}

		// 3. GPU Temperature
		if strings.Contains(currentSection, "amdgpu") || strings.Contains(currentSection, "nouveau") {
			if strings.Contains(labelLower, "edge") || strings.Contains(labelLower, "junction") || strings.Contains(labelLower, "temp1") {
				gpu = round1(tempVal)
			}
			continue
		}

		// 4. System / Logic Board Temperature
		if strings.Contains(currentSection, "acpitz") && strings.Contains(labelLower, "temp1") {
			system = round1(tempVal)
			continue
		}
	}

	return cpuCores, gpu, storage, system, nil
}

func getGPUTemp(sensors []host.TemperatureStat) float64 {
	// Try nvidia-smi first
	cmd := exec.Command("nvidia-smi", "--query-gpu=temperature.gpu", "--format=csv,noheader,nounits")
	out, err := cmd.Output()
	if err == nil {
		valStr := strings.TrimSpace(string(out))
		if valStr != "" {
			if v, err := strconv.ParseFloat(valStr, 64); err == nil {
				return v
			}
		}
	}

	// Fallback to amdgpu / nouveau / edge / junction in sensors
	for _, sensor := range sensors {
		name := strings.ToLower(sensor.SensorKey)
		if strings.Contains(name, "amdgpu") || strings.Contains(name, "nouveau") {
			return sensor.Temperature
		}
	}
	for _, sensor := range sensors {
		name := strings.ToLower(sensor.SensorKey)
		if strings.Contains(name, "edge") || strings.Contains(name, "junction") {
			return sensor.Temperature
		}
	}
	return 0
}

func parseStorageTemps(sensors []host.TemperatureStat) []StorageTemp {
	var list []StorageTemp

	// Glob nvme device temperatures
	matches, err := filepath.Glob("/sys/class/nvme/nvme*/device/temperature")
	if err == nil && len(matches) > 0 {
		for _, path := range matches {
			parts := strings.Split(path, "/")
			name := "Storage"
			for i, p := range parts {
				if strings.HasPrefix(p, "nvme") && i < len(parts)-1 {
					name = p
					break
				}
			}

			data, err := os.ReadFile(path)
			if err == nil {
				valStr := strings.TrimSpace(string(data))
				if raw, err := strconv.ParseFloat(valStr, 64); err == nil {
					list = append(list, StorageTemp{
						Name: strings.ToUpper(name),
						Temp: round1(raw / 1000.0),
					})
				}
			}
		}
	}

	// Fallback to gopsutil nvme composite sensors
	if len(list) == 0 {
		for _, sensor := range sensors {
			name := strings.ToLower(sensor.SensorKey)
			if strings.Contains(name, "nvme") && strings.Contains(name, "composite") {
				parts := strings.Split(sensor.SensorKey, "_")
				driveName := "NVME SSD"
				if len(parts) > 0 {
					driveName = strings.ToUpper(parts[0])
				}
				list = append(list, StorageTemp{
					Name: driveName,
					Temp: round1(sensor.Temperature),
				})
			}
		}
	}

	return list
}

func updateMetrics() {
	for {
		data := DashboardData{}

		// 1. Battery
		data.Battery = parseBattery()

		// 2. Usage
		if percent, err := cpu.Percent(0, false); err == nil && len(percent) > 0 {
			data.Usage.CPU = round1(percent[0])
		}
		if vm, err := mem.VirtualMemory(); err == nil {
			data.Usage.RAM = round1(vm.UsedPercent)
		}
		if du, err := disk.Usage("/"); err == nil {
			data.Usage.Disk = round1(du.UsedPercent)
		}

		// 3. Temps
		// Try parseSensorsCommand first (executes sensors command and parses it)
		cpuCores, gpu, storage, system, err := parseSensorsCommand()
		if err == nil && len(cpuCores) > 0 {
			data.Temp.CPUCores = cpuCores
			data.Temp.GPU = gpu
			data.Temp.Storage = storage
			data.Temp.System = system
		}

		// Run gopsutil host.SensorsTemperatures to fill any empty/missing values
		sensors, _ := host.SensorsTemperatures()

		if len(data.Temp.CPUCores) == 0 {
			if len(sensors) > 0 {
				for _, sensor := range sensors {
					name := strings.ToLower(sensor.SensorKey)
					if strings.Contains(name, "coretemp") && (strings.Contains(name, "core") || strings.Contains(name, "package")) {
						tempVal := sensor.Temperature
						tempInt := int(tempVal)
						if tempInt == 95 || tempInt == 0 {
							continue
						}
						parts := strings.Split(sensor.SensorKey, "_")
						coreName := "Core"
						if strings.Contains(name, "package") {
							coreName = "CPU Package"
						} else if len(parts) > 2 {
							coreName = "Core " + parts[2]
						} else if len(parts) > 1 {
							coreName = "Core " + parts[1]
						}
						data.Temp.CPUCores = append(data.Temp.CPUCores, CoreTemp{
							Name: coreName,
							Temp: round1(tempVal),
						})
					}
					if strings.Contains(name, "k10temp") && strings.Contains(name, "tctl") {
						tempVal := sensor.Temperature
						tempInt := int(tempVal)
						if tempInt == 95 || tempInt == 0 {
							continue
						}
						data.Temp.CPUCores = append(data.Temp.CPUCores, CoreTemp{
							Name: "CPU Tctl",
							Temp: round1(tempVal),
						})
					}
				}
			}
		}

		if data.Temp.GPU == 0 {
			data.Temp.GPU = getGPUTemp(sensors)
		}

		if len(data.Temp.Storage) == 0 {
			data.Temp.Storage = parseStorageTemps(sensors)
		}

		if data.Temp.System == 0 {
			for _, sensor := range sensors {
				name := strings.ToLower(sensor.SensorKey)
				if strings.Contains(name, "acpitz") {
					data.Temp.System = round1(sensor.Temperature)
					break
				}
			}
		}

		// Absolute fallback UI protection
		if len(data.Temp.CPUCores) == 0 {
			data.Temp.CPUCores = []CoreTemp{{"CPU", 0.0}}
		}
		if len(data.Temp.Storage) == 0 {
			data.Temp.Storage = []StorageTemp{{"STORAGE", 0.0}}
		}

		cacheLock.Lock()
		cache = data
		cacheLock.Unlock()

		time.Sleep(1500 * time.Millisecond)
	}
}

func migrateLegacyHistory() {
	legacyFile := filepath.Join("data", "history.json")
	if _, err := os.Stat(legacyFile); os.IsNotExist(err) {
		return
	}

	log.Println("Migrating legacy history.json to daily logs...")
	data, err := os.ReadFile(legacyFile)
	if err != nil {
		log.Printf("Failed to read legacy history file: %v", err)
		return
	}

	var legacyRecords []HistoryRecord
	if err := json.Unmarshal(data, &legacyRecords); err != nil {
		log.Printf("Failed to parse legacy history: %v", err)
		return
	}

	grouped := make(map[string][]HistoryRecord)
	for _, rec := range legacyRecords {
		dateStr := time.Unix(rec.Timestamp, 0).Format("2006-01-02")
		grouped[dateStr] = append(grouped[dateStr], rec)
	}

	for dateStr, records := range grouped {
		dailyFile := filepath.Join("data", fmt.Sprintf("history_%s.json", dateStr))
		var existing []HistoryRecord
		if fData, err := os.ReadFile(dailyFile); err == nil {
			json.Unmarshal(fData, &existing)
		}

		merged := append(existing, records...)
		sort.Slice(merged, func(i, j int) bool {
			return merged[i].Timestamp < merged[j].Timestamp
		})

		fData, err := json.Marshal(merged)
		if err == nil {
			os.WriteFile(dailyFile, fData, 0644)
		}
	}

	if err := os.Remove(legacyFile); err != nil {
		log.Printf("Failed to remove legacy history file: %v", err)
	} else {
		log.Println("Legacy history migration completed successfully.")
	}
}

func cleanupOldHistory(retentionDays int) {
	files, err := filepath.Glob(filepath.Join("data", "history_*.json"))
	if err != nil {
		return
	}

	cutoff := time.Now().AddDate(0, 0, -retentionDays)

	for _, file := range files {
		filename := filepath.Base(file)
		parts := strings.Split(strings.TrimSuffix(filename, ".json"), "_")
		if len(parts) != 2 {
			continue
		}
		dateStr := parts[1]
		fileDate, err := time.Parse("2006-01-02", dateStr)
		if err != nil {
			continue
		}
		if fileDate.Before(cutoff) {
			os.Remove(file)
		}
	}
}

func recordHistoryRoutine() {
	// Ensure data directory exists
	os.MkdirAll("data", 0755)

	// Run migration from legacy format
	migrateLegacyHistory()

	// Load today's history on startup
	todayStr := time.Now().Format("2006-01-02")
	todayFile := filepath.Join("data", fmt.Sprintf("history_%s.json", todayStr))

	if fileData, err := os.ReadFile(todayFile); err == nil {
		var loadedHistory []HistoryRecord
		if err := json.Unmarshal(fileData, &loadedHistory); err == nil {
			historyLock.Lock()
			history = loadedHistory
			historyLock.Unlock()
		}
	}

	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()

	for {
		<-ticker.C

		cacheLock.RLock()
		currentData := cache
		cacheLock.RUnlock()

		now := time.Now()
		currentDateStr := now.Format("2006-01-02")
		record := HistoryRecord{
			Timestamp: now.Unix(),
			Data:      currentData,
		}

		historyLock.Lock()

		// If date changed, reset active history for the new day
		if len(history) > 0 {
			lastRec := history[len(history)-1]
			lastDateStr := time.Unix(lastRec.Timestamp, 0).Format("2006-01-02")
			if lastDateStr != currentDateStr {
				history = nil
			}
		}

		history = append(history, record)

		// Save to daily file
		currentDailyFile := filepath.Join("data", fmt.Sprintf("history_%s.json", currentDateStr))
		if fileData, err := json.Marshal(history); err == nil {
			os.WriteFile(currentDailyFile, fileData, 0644)
		}
		historyLock.Unlock()

		// Run retention cleanup in background
		go cleanupOldHistory(30)
	}
}

func main() {
	// Start polling
	go updateMetrics()
	go recordHistoryRoutine()

	// Wait for first tick
	time.Sleep(500 * time.Millisecond)

	http.HandleFunc("/style.css", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "style.css")
	})

	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		tmpl, err := template.New("index.html").Funcs(template.FuncMap{
			"fmt": func(f float64) string {
				return fmt.Sprintf("%.1f", f)
			},
		}).ParseFiles("index.html")
		
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		cacheLock.RLock()
		data := cache
		cacheLock.RUnlock()

		err = tmpl.Execute(w, data)
		if err != nil {
			log.Printf("Template error: %v", err)
		}
	})

	http.HandleFunc("/api/history/dates", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		files, err := filepath.Glob(filepath.Join("data", "history_*.json"))
		if err != nil {
			w.Write([]byte("[]"))
			return
		}

		dates := []string{}
		for _, file := range files {
			filename := filepath.Base(file)
			parts := strings.Split(strings.TrimSuffix(filename, ".json"), "_")
			if len(parts) == 2 {
				dates = append(dates, parts[1])
			}
		}

		sort.Slice(dates, func(i, j int) bool {
			return dates[i] > dates[j]
		})

		// Ensure today is always in the list
		todayStr := time.Now().Format("2006-01-02")
		hasToday := false
		for _, d := range dates {
			if d == todayStr {
				hasToday = true
				break
			}
		}
		if !hasToday {
			dates = append([]string{todayStr}, dates...)
		}

		json.NewEncoder(w).Encode(dates)
	})

	http.HandleFunc("/api/history", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		dateParam := r.URL.Query().Get("date")
		if dateParam == "" {
			historyLock.RLock()
			data := history
			historyLock.RUnlock()
			json.NewEncoder(w).Encode(data)
			return
		}

		matched, err := regexp.MatchString(`^\d{4}-\d{2}-\d{2}$`, dateParam)
		if err != nil || !matched {
			http.Error(w, "Invalid date format. Expected YYYY-MM-DD", http.StatusBadRequest)
			return
		}

		dailyFile := filepath.Join("data", fmt.Sprintf("history_%s.json", dateParam))
		fileData, err := os.ReadFile(dailyFile)
		if err != nil {
			w.Write([]byte("[]"))
			return
		}

		w.Write(fileData)
	})

	http.HandleFunc("/lastday", func(w http.ResponseWriter, r *http.Request) {
		tmpl, err := template.New("lastday.html").Funcs(template.FuncMap{
			"fmt": func(f float64) string {
				return fmt.Sprintf("%.1f", f)
			},
		}).ParseFiles("lastday.html")
		
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		cacheLock.RLock()
		data := cache
		cacheLock.RUnlock()

		err = tmpl.Execute(w, data)
		if err != nil {
			log.Printf("Template error: %v", err)
		}
	})

	log.Println("SYSMON Server running on http://localhost:8080")
	log.Fatal(http.ListenAndServe(":8080", nil))
}
