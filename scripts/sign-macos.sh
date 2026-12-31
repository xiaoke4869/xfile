#!/bin/sh
set -eu

bundle=${1:?Missing app bundle}
identity=${XFILE_MACOS_SIGN_IDENTITY:-}
if [ -z "$identity" ]; then
    echo "未配置 XFILE_MACOS_SIGN_IDENTITY，使用临时签名。重新构建后 macOS 可能再次询问文件访问权限。" >&2
    codesign --force --sign - "$bundle"
    codesign --verify --deep --strict "$bundle"
else
    codesign --force --options runtime --timestamp --sign "$identity" "$bundle"
    # Check the Apple Developer ID Application certificate even for a keychain hash.
    codesign --verify --deep --strict \
        --test-requirement='=anchor apple generic and certificate leaf[field.1.2.840.113635.100.6.1.13] exists' "$bundle"
fi
