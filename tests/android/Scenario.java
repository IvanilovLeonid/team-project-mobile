package ru.mad.luchshaya.tests;

import android.app.*;
import android.content.Intent;
import android.os.Bundle;
import android.os.SystemClock;
import android.view.ViewGroup;
import android.webkit.WebView;
import java.util.concurrent.*;
import java.util.concurrent.atomic.AtomicReference;

// Run only on a fresh test profile against a seeded HTTPS test server.
public final class Scenario extends Instrumentation {
    private WebView web;
    @Override public void onCreate(Bundle args) { super.onCreate(args); start(); }

    private String evaluate(String code) throws Exception {
        CountDownLatch gate = new CountDownLatch(1);
        AtomicReference<String> result = new AtomicReference<>();
        runOnMainSync(() -> web.evaluateJavascript(code, value -> {
            result.set(value);
            gate.countDown();
        }));
        if (!gate.await(90,TimeUnit.SECONDS)) throw new AssertionError("WebView timeout");
        return result.get();
    }
    private void waitUntil(String expression) throws Exception {
        long end = SystemClock.elapsedRealtime()+120000;
        do {
            if ("true".equals(evaluate("Boolean("+expression+")"))) return;
            SystemClock.sleep(500);
        } while (SystemClock.elapsedRealtime()<end);
        throw new AssertionError(expression+" / "+evaluate("document.body.innerText.slice(0,120)"));
    }
    private void click(String action) throws Exception {
        waitUntil("document.querySelector('[data-act="+action+"]')");
        evaluate("document.querySelector('[data-act="+action+"]').click()");
    }
    @Override public void onStart() {
        Bundle report = new Bundle();
        try {
            Intent intent = new Intent().setClassName("ru.mad.luchshaya","ru.mad.luchshaya.MainActivity")
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
            Activity activity = startActivitySync(intent);
            runOnMainSync(() -> {
                ViewGroup content = activity.findViewById(android.R.id.content);
                web = (WebView) ((ViewGroup) content.getChildAt(0)).getChildAt(0);
            });
            click("register");
            String id = java.util.UUID.randomUUID().toString();
            evaluate("document.querySelector('#email').value='test-" + id + "@example.test'");
            evaluate("document.querySelector('#password').value='" + java.util.UUID.randomUUID() + "'");
            click("submit");
            waitUntil("document.querySelector('#start_date')");
            click("search");
            waitUntil("document.querySelector('[data-no=\"203\"]')");
            evaluate("document.querySelector('[data-no=\"203\"]').click()");
            waitUntil("document.querySelector('strong')?.innerText.replace(/[^0-9]/g,'')==='8400'");
            click("book");
            waitUntil("document.querySelector('.seal')");
            evaluate("location.reload()");
            waitUntil("document.querySelector('#count')");
            click("mine");
            waitUntil("document.querySelector('.ticket')?.innerText.includes('203')");
            click("ask");
            click("cancel");
            waitUntil("document.body.innerText.includes('Бронь отменена')");
            report.putString("stream","PASS registration, booking, amount, reload and cancellation");
            finish(Activity.RESULT_OK, report);
        } catch(Throwable t) {
            report.putString("stream","FAIL "+t);
            finish(Activity.RESULT_CANCELED, report);
        }
    }
}
