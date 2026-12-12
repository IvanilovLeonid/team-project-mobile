package ru.mad.luchshaya;

import android.app.Activity;
import android.graphics.Insets;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.view.WindowInsets;
import android.webkit.*;
import android.widget.Button;
import android.widget.FrameLayout;
import android.window.OnBackInvokedDispatcher;

public final class MainActivity extends Activity {
    private WebView web;
    private static final String ORIGIN = "https://" + Endpoint.HOST + "/";

    static boolean allowed(Uri url) {
        return "https".equals(url.getScheme())
                && Endpoint.HOST.equalsIgnoreCase(url.getEncodedAuthority());
    }

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        FrameLayout root = new FrameLayout(this);
        WebView.setWebContentsDebuggingEnabled(false);
        web = new WebView(this);
        root.addView(web);
        Button retry = new Button(this);
        retry.setText("Нет соединения. Повторить");
        retry.setVisibility(Button.GONE);
        retry.setOnClickListener(v -> web.loadUrl(ORIGIN));
        root.addView(retry);
        WebSettings settings = web.getSettings();
        settings.setAllowFileAccess(false);
        settings.setAllowContentAccess(false);
        settings.setMixedContentMode(WebSettings.MIXED_CONTENT_NEVER_ALLOW);
        settings.setJavaScriptEnabled(true);
        CookieManager.getInstance().setAcceptThirdPartyCookies(web, false);
        web.setWebViewClient(new WebViewClient() {
            @Override public boolean shouldOverrideUrlLoading(WebView w, WebResourceRequest r) {
                return !allowed(r.getUrl());
            }
            @Override public WebResourceResponse shouldInterceptRequest(WebView w, WebResourceRequest r) {
                return allowed(r.getUrl()) ? null : new WebResourceResponse("text/plain", "UTF-8", null);
            }
            @Override public void onPageStarted(WebView w, String url, android.graphics.Bitmap icon) {
                retry.setVisibility(Button.GONE);
            }
            @Override public void onReceivedError(WebView w, WebResourceRequest r, WebResourceError error) {
                if (r.isForMainFrame()) retry.setVisibility(Button.VISIBLE);
            }
            @Override public void onReceivedHttpError(WebView w, WebResourceRequest r, WebResourceResponse response) {
                if (r.isForMainFrame()) retry.setVisibility(Button.VISIBLE);
            }
        });
        if (Build.VERSION.SDK_INT >= 30) {
            getWindow().setDecorFitsSystemWindows(false);
            root.setOnApplyWindowInsetsListener((v, insets) -> {
                Insets safe = insets.getInsets(WindowInsets.Type.systemBars()
                        | WindowInsets.Type.displayCutout() | WindowInsets.Type.ime());
                v.setPadding(safe.left, safe.top, safe.right, safe.bottom);
                return WindowInsets.CONSUMED;
            });
        }
        setContentView(root);
        if (Build.VERSION.SDK_INT >= 33) {
            getOnBackInvokedDispatcher().registerOnBackInvokedCallback(
                    OnBackInvokedDispatcher.PRIORITY_DEFAULT, this::navigateBack);
        }
        web.loadUrl(ORIGIN);
    }

    private void navigateBack() {
        web.evaluateJavascript("window.goBack && window.goBack()", result -> {
            if (!"true".equals(result)) finish();
        });
    }

    @Override public void onBackPressed() { navigateBack(); }

    @Override protected void onPause() {
        super.onPause();
        CookieManager.getInstance().flush();
    }

    @Override protected void onDestroy() {
        ((FrameLayout) web.getParent()).removeView(web);
        web.destroy();
        super.onDestroy();
    }
}
