#!/usr/bin/env bash
# Run on an ephemeral Ubuntu runner. Two Linux kernels, two NICs on one
# QEMU socket link. No TAP device, port forwarding, bridge or external routes.
set -euo pipefail
dest=$(realpath "$1")
root=$PWD
tmp=$(mktemp -d)
cd "$tmp"
kernel=$(find /boot -maxdepth 1 -name 'vmlinuz-*-generic' | sort -V | tail -1)
ver=${kernel#/boot/vmlinuz-}
if ! modinfo -k "$ver" e1000 >/dev/null 2>&1; then
    sudo apt-get install -qq --no-install-recommends "linux-modules-extra-$ver"
fi
sudo cat "$kernel" > kernel
cp "$root/kite-host" kite
reader=$(./kite identity reader | awk '/SHA-256/{print $NF}')
writer=$(./kite identity writer | awk '/SHA-256/{print $NF}')
for role in reader writer; do
    other=reader; ip=2; op=measure
    if [ "$role" = reader ]; then other=writer; ip=1; op=listen; fi
    d="$tmp/$role"
    mkdir -p "$d"/{bin,dev,proc,sys,tmp}
    cp /usr/bin/busybox "$d/bin/" || cp /bin/busybox "$d/bin/"
    cp kite "$role.key" reader.crt writer.crt "$d"
    cat > "$d/init" <<'INIT'
#!/bin/busybox sh
export PATH=/bin
/bin/busybox --install -s /bin
mount -t proc proc /proc
mount -t sysfs sysfs /sys
mount -t devtmpfs devtmpfs /dev
ip link set lo up
INIT
    while read -r opmod path rest; do
        [ "$opmod" = insmod ] || continue
        file=$(basename "${path%.zst}")
        case "$path" in
            *.zst) zstd -dc "$path" > "$d/$file";;
            *.xz) file=${file%.xz}; xz -dc "$path" > "$d/$file";;
            *) cp "$path" "$d/$file";;
        esac
        echo "insmod /$file" >> "$d/init"
    done < <(modprobe -S "$ver" --show-depends e1000)
    cat >> "$d/init" <<EOF
ip link set eth0 up
ip addr add 10.77.0.$ip/30 dev eth0
sleep $ip
for transport in quic tcp; do
    flag=
    [ "\$transport" = tcp ] && flag=-tcp
    /kite $op -id $role -peer $other.crt -pin ${!other} -addr 10.77.0.1:9443 \$flag > /tmp/log 2>&1 || { echo KITE_FAIL; tail -2 /tmp/log; poweroff -f; }
    if [ "$role" = writer ]; then cat /tmp/log; sleep 1; else grep -q 'committed=68 ' /tmp/log || { echo KITE_FAIL; poweroff -f; }; fi
done
echo KITE_PASS
poweroff -f
EOF
    chmod +x "$d/init"
    (cd "$d"; find . -print0 | cpio --null -o -H newc --quiet | gzip -1 > "$tmp/$role.img")
done
accel=tcg
if [ -w /dev/kvm ]; then accel=kvm; fi
echo "Linux $ver, QEMU $accel"
qemu-system-x86_64 --version | head -1
boot() {
    timeout 150 qemu-system-x86_64 -accel "$accel" -m 384 -smp 1 -no-reboot \
      -display none -nodefaults -serial "file:$1.log" -monitor none \
      -kernel kernel -initrd "$1.img" -append 'console=ttyS0 quiet rdinit=/init panic=-1 net.ifnames=0' \
      -netdev "socket,id=lan,$2=127.0.0.1:24361" -device "e1000,netdev=lan,mac=52:54:00:11:22:0$3"
}
boot reader listen 1 & rp=$!
sleep 3
boot writer connect 2 & wp=$!
wait "$wp" || true
wait "$rp" || true
for role in reader writer; do
    grep -q KITE_PASS "$role.log" || { tail -15 "$role.log" | cut -c1-140; exit 1; }
done
python3 "$root/lab/hosts/peers.py" --guest-log "$dest" writer.log
