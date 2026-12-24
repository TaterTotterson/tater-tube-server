# Sourced by both Docker services before either drops privileges.
tatermount_has_fuse_access() {
    [[ -c /dev/fuse ]] || return 1
    local field value
    while read -r field value; do
        if [[ "$field" == "CapEff:" && "$value" =~ ^[[:xdigit:]]+$ ]]; then
            # Linux CAP_SYS_ADMIN is bit 21.
            (( (16#$value & (1 << 21)) != 0 ))
            return $?
        fi
    done </proc/self/status
    return 1
}

if [[ -z "${TATERMOUNT+x}" ]]; then
    TATERMOUNT=0
    if tatermount_has_fuse_access; then
        TATERMOUNT=1
    fi
fi
export TATERMOUNT
