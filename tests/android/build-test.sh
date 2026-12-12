#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."
bt="$ANDROID_HOME/build-tools/36.0.0"
jar="$ANDROID_HOME/platforms/android-36/android.jar"
mkdir -p build/check
"$bt/aapt2" link -I "$jar" --manifest tests/android/AndroidManifest.xml -o build/check/base.apk
javac -encoding UTF-8 --release 11 -cp "$jar" -d build/check tests/android/Scenario.java
"$bt/d8" --min-api 29 --lib "$jar" --output build/check build/check/ru/mad/luchshaya/tests/*.class
cd build/check
jar uf base.apk classes.dex
"$bt/zipalign" -f 4 base.apk aligned.apk
"$bt/apksigner" sign --ks ../debug.jks --ks-pass pass:android --out checks.apk aligned.apk
"$bt/apksigner" verify checks.apk
