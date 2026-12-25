package com.easytier.jni;

/**
 * Exact JNI facade matching EasyTier/easytier-contrib/easytier-android-jni/src/lib.rs.
 *
 * Package and method names MUST stay in com.easytier.jni.EasyTierJNI because the Rust
 * exports are hardcoded as Java_com_easytier_jni_EasyTierJNI_*.
 */
public final class EasyTierJNI {
    private static final boolean NATIVE_LOADED;
    private static final String LOAD_ERROR;

    static {
        boolean loaded = false;
        String error = null;
        try {
            System.loadLibrary("easytier_android_jni");
            loaded = true;
        } catch (UnsatisfiedLinkError e) {
            error = e.getMessage() != null ? e.getMessage() : "libeasytier_android_jni.so not found";
        }
        NATIVE_LOADED = loaded;
        LOAD_ERROR = error;
    }

    private EasyTierJNI() {}

    public static boolean isNativeLoaded() {
        return NATIVE_LOADED;
    }

    public static String getLoadError() {
        return LOAD_ERROR;
    }

    // Network management APIs
    public static native int setTunFd(String instanceName, int fd);
    public static native int parseConfig(String config);
    public static native int runNetworkInstance(String config);
    public static native int retainNetworkInstance(String[] instanceNames);
    public static native int deleteNetworkInstance(String instanceName);
    public static native String collectNetworkInfos(int maxLength);
    public static native String listInstances(int maxLength);
    public static native String callJsonRpc(
        String serviceName,
        String methodName,
        String domainName,
        String payloadJson
    );
    public static native String getLastError();

    // Managed config-server client APIs
    public static native int startConfigServerClient(
        String configServerUrl,
        String hostname,
        String machineId,
        boolean secureMode,
        ConfigServerEventCallback callback
    );
    public static native int stopConfigServerClient();
    public static native boolean isConfigServerClientConnected();
}
