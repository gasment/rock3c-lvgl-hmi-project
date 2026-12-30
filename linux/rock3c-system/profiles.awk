# Usage: awk -v profile=dsi -v dsi_dtb=... -v hdmi_dtb=... -v fast_kernel=... -f profiles.awk stock.conf current.conf
function name(line,   fields) {
    split(line, fields)
    return tolower(fields[1])
}
function emit(id, title, output, dtb, image, args) {
    print "label rock3c-" id
    print "    menu label " title
    print "    fdt " dtb
    print "    linux " image
    printf "%s", boot_lines
    print boot_args " rock3c_output=" output args
    print ""
}
FNR == NR {
    input[FNR] = $0
    if (tolower($1) == "default") {
        defaults++
        stock = $2
    }
    if (tolower($1) == "label" && !first)
        first = $2
    next
}
FNR == 1 {
    if (!stock)
        stock = first
    if (defaults > 1 || !stock || stock ~ /^rock3c-(dsi|dsi-stock|hdmi)$/)
        invalid = 1
    for (i = 1; i in input; i++) {
        line = input[i]
        sub(/^[[:space:]]+/, "", line)
        split(line, words)
        key = name(line)
        if (key == "label") {
            selected = words[2] == stock
            if (selected)
                labels++
            continue
        }
        if (!selected)
            continue
        if (key == "linux" || key == "kernel") {
            kernels++
            stock_kernel = words[2]
            continue
        } else if (key == "append") {
            appends++
            boot_args = input[i]
            if (boot_args ~ /(^|[[:space:]])rock3c_output=/)
                invalid = 1
            continue
        } else if (key == "fdtoverlays" || key == "devicetree-overlay")
            invalid = 1
        else if (key ~ /^(fdt|fdtdir|devicetree|devicetreedir|menu)$/ || !key || key ~ /^#/)
            continue
        boot_lines = boot_lines input[i] "\n"
    }
    if (labels != 1 || kernels != 1 || appends != 1 || !stock_kernel)
        invalid = 1
    if (invalid)
        exit 1
    if (default_label)
        print "default " default_label
    else
        print "default rock3c-" (profile == "dsi-stock" && !fast_kernel ? "dsi" : profile)
}
$0 == "# BEGIN ROCK3C DISPLAY PROFILES" { managed = 1; next }
$0 == "# END ROCK3C DISPLAY PROFILES" { managed = 0; next }
$0 == "# BEGIN ROCK3C LIVE DCS TRIAL" { trial = 1; next }
$0 == "# END ROCK3C LIVE DCS TRIAL" { trial = 0; next }
!managed && !trial && tolower($1) != "default" { print }
END {
    if (invalid || managed || trial || labels != 1)
        exit 1
    print "# BEGIN ROCK3C DISPLAY PROFILES"
    if (fast_kernel) {
        emit("dsi", "ROCK 3C DSI", "dsi", dsi_dtb, fast_kernel, " dw_mipi_dsi.qt_hmi_live_dcs=1")
        emit("dsi-stock", "ROCK 3C DSI (stock kernel / DPMS)", "dsi", dsi_dtb, stock_kernel, "")
    } else {
        emit("dsi", "ROCK 3C DSI", "dsi", dsi_dtb, stock_kernel, "")
    }
    emit("hdmi", "ROCK 3C HDMI", "hdmi", hdmi_dtb, stock_kernel, "")
    print "# END ROCK3C DISPLAY PROFILES"
}

