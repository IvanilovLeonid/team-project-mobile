#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
mode=${1:-debug}
[[ $mode == debug || $mode == release ]] || { echo "Usage: bash build.sh [debug|release]" >&2; exit 2; }
sdk="${ANDROID_HOME:?Set ANDROID_HOME}"
bt="$sdk/build-tools/36.0.0"
android="$sdk/platforms/android-36/android.jar"
host=${APP_HOST:-hotel.example.org}
[[ $host =~ ^([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+[a-z]{2,}$ ]] || { echo "Expected a lowercase DNS name" >&2; exit 2; }
if [[ $mode == release ]]; then
  : "${APP_HOST:?Set APP_HOST}" "${RELEASE_STORE:?}" "${STORE_PASS:?}" "${KEY_ALIAS:?}" "${KEY_PASS:?}"
  [[ $host != hotel.example.org ]] || exit 2
fi
mkdir -p build
out=$(mktemp -d build/apk.XXXXXX)
mkdir "$out/classes"
printf 'package ru.mad.luchshaya; final class Endpoint { static final String HOST = "%s"; }\n' "$host" > "$out/Endpoint.java"
"$bt/aapt2" compile --dir app/res -o "$out/res.zip"
"$bt/aapt2" link -I "$android" --manifest app/AndroidManifest.xml -o "$out/base.apk" "$out/res.zip"
javac -encoding UTF-8 --release 11 -cp "$android" -d "$out/classes" app/src/*.java "$out/Endpoint.java"
jar cf "$out/input.jar" -C "$out/classes" .
if [[ $mode == release ]]; then
  java -cp "$bt/lib/d8.jar" com.android.tools.r8.R8 --release --min-api 29 --lib "$android" \
    --pg-conf app/r8.pro --pg-map-output build/mapping.txt --output "$out" "$out/input.jar"
  signing=(--ks "$RELEASE_STORE" --ks-key-alias "$KEY_ALIAS" --ks-pass env:STORE_PASS --key-pass env:KEY_PASS)
else
  java -cp "$bt/lib/d8.jar" com.android.tools.r8.D8 --min-api 29 --lib "$android" --output "$out" "$out/input.jar"
  if [[ ! -f build/debug.jks ]]; then
    keytool -genkeypair -keystore build/debug.jks -alias androiddebugkey -keyalg RSA -keysize 2048 -validity 3650 -storepass android -keypass android -dname "CN=Android Debug"
  fi
  signing=(--ks build/debug.jks --ks-pass pass:android)
fi
jar uf "$out/base.apk" -C "$out" classes.dex
"$bt/zipalign" -f 4 "$out/base.apk" "$out/aligned.apk"
apk="build/Luchshaya-$mode.apk"
"$bt/apksigner" sign "${signing[@]}" --out "$apk" "$out/aligned.apk"
"$bt/apksigner" verify --verbose --print-certs "$apk"
"$bt/aapt2" dump badging "$apk" | grep -F "targetSdkVersion:'36'"
