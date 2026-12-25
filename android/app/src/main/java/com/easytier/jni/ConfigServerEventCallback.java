package com.easytier.jni;

/**
 * Callback interface invoked by libeasytier_android_jni.so for remote config-server events.
 * Method signature must remain exact: onEvent(Ljava/lang/String;)V.
 */
public interface ConfigServerEventCallback {
    void onEvent(String eventJson);
}
