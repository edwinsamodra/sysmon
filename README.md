# SYSMON

A precise, lightweight, and real-time hardware telemetry dashboard for system administrators, developers, and power users. Designed with a minimal, high-density, avionics-style interface, it is perfect for secondary monitors, embedded displays, or quick system health checks.

## Features

- **Real-Time Telemetry Dashboard**: Live monitoring of battery level, charging status, voltages, component temperatures, and system utilization (CPU, RAM, Storage).
- **Multi-Sensor Thermal Monitoring**: Glob-based discovery for CPU cores, GPU die, NVMe storage drives, and motherboard logic board sensors.
- **Automated Log Rotation**: Telemetry data is recorded every minute and cleanly partitioned into daily history files (`data/history_YYYY-MM-DD.json`).
- **Telemetry Timeline Charting**: View historical charts (up to 24H relative or full historical days) for utilization, thermals, battery percentages, and battery voltage using a clean Chart.js implementation.
- **Built-in Data Retention**: Automatically prunes historical logs older than 30 days to prevent disk bloat.
- **Seamless Data Migration**: Automatically migrates unified legacy `history.json` files into organized daily log files on startup.
- **Mobile Friendly**: Responsive web UI optimized for touch targets, with viewport scaling protections preventing browser auto-zooming.

## Tech Stack

- **Backend**: Go (Golang)
- **Telemetry Collector**: `github.com/shirou/gopsutil/v3` (falls back to system commands like `upower`, `sensors`, and `nvidia-smi` when necessary)
- **Frontend**: HTML5, Vanilla CSS, Tailwind CSS (for styling), Lucide Icons, Chart.js

## Getting Started

### Prerequisites

- Go 1.18 or higher installed on your system.
- Standard hardware sensor tools (e.g., `lm-sensors`, `upower`, `nvidia-smi` on Linux; natively supported on macOS).

### Installation & Run

1. Clone the repository and navigate to the project directory:
   ```bash
   cd sysmon
   ```

2. Run the application:
   ```bash
   go run main.go
   ```

3. Open your browser and navigate to:
   - Live Dashboard: [http://localhost:8080](http://localhost:8080)
   - Telemetry History: [http://localhost:8080/lastday](http://localhost:8080/lastday)

### Project Structure

- `main.go`: Main backend server, API handlers, data polling, log rotation, and retention worker.
- `index.html`: Real-time system monitoring panel.
- `lastday.html`: Interactive charting interface for daily and historical telemetry analysis.
- `style.css`: Core design system variables, glassmorphism UI rules, and animations.
- `data/`: Directory where daily telemetry history logs are saved (automatically created and excluded in `.gitignore`).

## License

This project is licensed under the MIT License - see the LICENSE file for details.
