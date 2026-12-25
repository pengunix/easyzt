# Keep EasyTier JNI entrypoints and callback intact
-keep class com.easytier.jni.EasyTierJNI {
    public static native <methods>;
}
-keep interface com.easytier.jni.ConfigServerEventCallback {
    void onEvent(java.lang.String);
}
-keep class * implements com.easytier.jni.ConfigServerEventCallback {
    public void onEvent(java.lang.String);
}
