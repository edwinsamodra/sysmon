#!/bin/bash

# Fungsi untuk memberikan warna berdasarkan tingkatan suhu
get_color() {
    local temp=$1
    local temp_int=${temp%.*}
    
    if [ "$temp_int" -lt 65 ]; then
        echo -e "\033[1;32m${temp}°C (Aman)\033[0m"
    elif [ "$temp_int" -lt 80 ]; then
        echo -e "\033[1;33m${temp}°C (Hangat)\033[0m"
    else
        echo -e "\033[1;31m${temp}°C (OVERHEAT!)\033[0m"
    fi
}

echo "========================================"
echo -e "         \033[1;36mSERVER TEMPERATURE REPORT\033[0m"
echo "========================================"
echo -e " Waktu Cek : $(date '+%d %b %Y - %H:%M:%S')"
echo "----------------------------------------"

# 1. MONITORING SUHU CPU
echo -e "\033[1;34m[ CPU Thermal ]\033[0m"
if command -v sensors &> /dev/null; then
    sensors | grep -E '(Core|Package|Package id|temp1)' | while read -r line; do
        label=$(echo "$line" | awk -F: '{print $1}' | xargs)
        temp_val=$(echo "$line" | awk -F: '{print $2}' | grep -oE '[0-9.]+' | head -n1)
        
        if [ ! -z "$temp_val" ]; then
            # Filter sensor hantu/palsu yang sering stuck di 95°C atau 0°C
            temp_int=${temp_val%.*}
            if [ "$temp_int" -eq 95 ] || [ "$temp_int" -eq 0 ]; then
                continue
            fi
            
            # Format tampilan diperbaiki di sini
            printf "  %-18s : %s\n" "$label" "$(get_color $temp_val)"
        fi
    done
else
    echo "  Sensor CPU tidak terdeteksi."
fi

# 2. MONITORING SUHU GPU
echo -e "\n\033[1;34m[ GPU Thermal ]\033[0m"
gpu_detected=false

if command -v nvidia-smi &> /dev/null; then
    nv_temp=$(nvidia-smi --query-gpu=temperature.gpu --format=csv,noheader,nounits 2>/dev/null)
    if [ ! -z "$nv_temp" ]; then
        printf "  %-18s : %s\n" "NVIDIA GPU" "$(get_color $nv_temp)"
        gpu_detected=true
    fi
fi

if [ "$gpu_detected" = false ]; then
    grep_gpu=$(sensors | grep -iE '(amdgpu|edge|junction|mem)' -A 3 2>/dev/null)
    if [ ! -z "$grep_gpu" ]; then
        echo "$grep_gpu" | grep -E '(edge|temp1|junction)' | while read -r line; do
            temp_val=$(echo "$line" | grep -oE '[0-9.]+' | head -n1)
            if [ ! -z "$temp_val" ]; then
                printf "  %-18s : %s\n" "AMD/Generic GPU" "$(get_color $temp_val)"
                gpu_detected=true
            fi
        done
    fi
fi

if [ "$gpu_detected" = false ]; then
    echo "  GPU dBi/Diskrit tidak aktif atau sleep."
fi

# 3. MONITORING SUHU STORAGE
echo -e "\n\033[1;34m[ Storage Thermal ]\033[0m"
storage_detected=false

if [ -d "/sys/class/nvme" ]; then
    for nvme in /sys/class/nvme/nvme*; do
        if [ -d "$nvme" ]; then
            name=$(basename "$nvme")
            if [ -f "$nvme/device/temperature" ]; then
                raw_temp=$(cat "$nvme/device/temperature")
                temp_val=$(echo "scale=1; $raw_temp / 1000" | bc 2>/dev/null)
                if [ ! -z "$temp_val" ]; then
                    printf "  %-18s : %s\n" "$name" "$(get_color $temp_val)"
                    storage_detected=true
                fi
            fi
        fi
    done
fi

if [ "$storage_detected" = false ]; then
    # Fallback jika lewat sysfs kosong, coba parsing langsung dari lm-sensors
    sensors | grep -i 'nvme' -A 2 | grep 'Composite' | while read -r line; do
        temp_val=$(echo "$line" | grep -oE '[0-9.]+' | head -n1)
        if [ ! -z "$temp_val" ]; then
            printf "  %-18s : %s\n" "NVMe Drive" "$(get_color $temp_val)"
            storage_detected=true
        fi
    done
fi

if [ "$storage_detected" = false ]; then
    echo "  Tidak ada sensor storage yang terbaca."
fi

echo "========================================"