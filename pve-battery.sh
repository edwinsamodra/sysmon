#!/bin/bash

# Path baterai sesuai spesifikasi sistem
BAT_PATH="/org/freedesktop/UPower/devices/battery_BAT1"

# Mengambil data mentah dari upower
RAW_DATA=$(upower -i $BAT_PATH)

# Jika data kosong (misal upower bermasalah atau baterai dicabut fisik)
if [ -z "$RAW_DATA" ]; then
    echo -e "\033[1;31m[ERROR]\033[0m Gagal mengambil data baterai dari $BAT_PATH."
    exit 1
fi

# Parsing data menggunakan awk/grep
STATE=$(echo "$RAW_DATA" | grep "state:" | awk '{print $2}')
PERCENTAGE=$(echo "$RAW_DATA" | grep "percentage:" | awk '{print $2}')
VOLTAGE=$(echo "$RAW_DATA" | grep "voltage:" | awk '{print $2, $3}')
ENERGY_NOW=$(echo "$RAW_DATA" | grep "energy:" | awk '{print $2}')
ENERGY_FULL=$(echo "$RAW_DATA" | grep "energy-full:" | awk '{print $2}')
ENERGY_DESIGN=$(echo "$RAW_DATA" | grep "energy-full-design:" | awk '{print $2}')

# Kalkulasi Battery Health (Kapasitas Maks Saat Ini / Kapasitas Desain Pabrik * 100)
if [ ! -z "$ENERGY_FULL" ] && [ ! -z "$ENERGY_DESIGN" ]; then
    HEALTH=$(echo "scale=2; ($ENERGY_FULL / $ENERGY_DESIGN) * 100" | bc 2>/dev/null)
    # Jika bc tidak terinstall, gunakan awk sebagai alternatif pencatatan
    if [ -z "$HEALTH" ]; then
        HEALTH=$(awk -v ef="$ENERGY_FULL" -v ed="$ENERGY_DESIGN" 'BEGIN {printf "%.2f", (ef/ed)*100}')
    fi
else
    HEALTH="N/A"
fi

# Cetak Ringkasan ke Terminal (Format Minimalis)
echo -e "========================================"
echo -e "         \033[1;36mBATTERY STATUS SUMMARY\033[0m"
echo -e "========================================"
echo -e " Status Pengisian : \033[1;33m$STATE\033[0m"
echo -e " Kapasitas Saat Ini: \033[1;32m$PERCENTAGE\033[0m"
echo -e " Tegangan (Voltage): $VOLTAGE"
echo -e "----------------------------------------"
echo -e " Desain Pabrik     : $ENERGY_DESIGN Wh"
echo -e " Max Charge Riil   : $ENERGY_FULL Wh"
echo -e " Kesehatan Baterai : \033[1;35m$HEALTH%\033[0m"
echo -e "========================================"