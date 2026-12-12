#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
mkdir -p build/web
cp app/web/* build/web/
cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" build/web/
cp "$(go env GOROOT)/LICENSE" build/web/GO-LICENSE
GOOS=js GOARCH=wasm go build -buildvcs=false -trimpath -ldflags="-s -w" -o build/web/engine.wasm ./engine
if [[ ${1:-} == web ]]; then exit; fi
sdk="${ANDROID_HOME:?Set ANDROID_HOME}"
bt="$sdk/build-tools/35.0.0"
if [[ ! -d $bt ]];then bt="$sdk/build-tools/android-15"; fi
jar="$sdk/platforms/android-35/android.jar"
mkdir -p build/classes
"$bt/aapt2" compile --dir app/res -o build/res.zip
"$bt/aapt2" link -I "$jar" --manifest app/AndroidManifest.xml -A build/web -o build/base.apk build/res.zip
javac -encoding UTF-8 --release 11 -cp "$jar" -d build/classes app/src/*.java
"$bt/d8" --min-api 29 --lib "$jar" --output build build/classes/ru/mad/luchshaya/*.class
cd build
zip -q base.apk classes.dex
"$bt/zipalign" -f 4 base.apk aligned.apk
if [[ ! -f debug.jks ]]; then
  keytool -genkeypair -keystore debug.jks -alias androiddebugkey -keyalg RSA -keysize 2048 -validity 3650 -storepass android -keypass android -dname "CN=Android Debug"
fi
"$bt/apksigner" sign --ks debug.jks --ks-pass pass:android --out Luchshaya.apk aligned.apk
"$bt/apksigner" verify --verbose Luchshaya.apk
