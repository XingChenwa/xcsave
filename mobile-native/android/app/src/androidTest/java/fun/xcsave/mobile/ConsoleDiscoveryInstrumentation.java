package fun.xcsave.mobile;

import android.app.Activity;
import android.app.Instrumentation;
import android.content.Intent;
import android.os.Build;
import android.os.Bundle;
import android.os.Process;
import android.os.SystemClock;
import org.json.JSONArray;
import org.json.JSONObject;
import java.io.File;
import java.io.FileOutputStream;
import java.net.DatagramSocket;
import java.net.InetAddress;
import java.net.InetSocketAddress;
import java.nio.charset.StandardCharsets;

/**
 * Runs the production LinkProperties -> Go network profile -> NDK socket path
 * inside the real target application's unprivileged UID. No AndroidX dependency.
 * Requires the separately built x86_64 engine when run on an x86_64 emulator.
 * A successful NAT unicast check does not establish physical LAN broadcast reachability.
 */
public final class ConsoleDiscoveryInstrumentation extends Instrumentation {
    private Bundle arguments;
    private SaveApplication app;
    private final JSONObject report = new JSONObject();
    private final JSONArray checks = new JSONArray();

    @Override public void onCreate(Bundle arguments) {
        super.onCreate(arguments);
        this.arguments = arguments == null ? new Bundle() : new Bundle(arguments);
        start();
    }

    @Override public void onStart() {
        int resultCode = Activity.RESULT_CANCELED;
        Activity visibleActivity = null;
        Bundle result = new Bundle();
        try {
            // ActivityThread invokes Application.onCreate after Instrumentation.onCreate.
            // Wait for that main-thread startup to finish before reading lateinit app services.
            waitForIdleSync();
            app = (SaveApplication)getTargetContext().getApplicationContext();
            String target = arguments.getString("target", "10.0.2.2");
            int port = Integer.parseInt(arguments.getString("port", "1006"));
            int timeoutMs = Integer.parseInt(arguments.getString("timeoutMs", "1800"));
            String expectedHostId = arguments.getString("expectedHostId", "aabbccddeeff");
            require(target.equals("10.0.2.2") || target.matches("127\\.0\\.0\\.[0-9]{1,3}"),
                    "fixture destination must be an explicit local emulator host alias");
            require(port > 0 && port <= 65535, "valid fixture UDP port");
            require(timeoutMs >= 250 && timeoutMs <= 10000, "bounded discovery timeout");
            require(Process.myUid() == app.getApplicationInfo().uid && Process.myUid() >= 10000,
                    "test executes as the target application UID, without root or shell identity");
            require(app.getApplicationInfo().targetSdkVersion == 36, "production target SDK is 36");
            report.put("schema", 1).put("uid", Process.myUid()).put("targetUid", app.getApplicationInfo().uid)
                    .put("androidSdk", Build.VERSION.SDK_INT).put("targetSdk", app.getApplicationInfo().targetSdkVersion)
                    .put("abi", Build.SUPPORTED_ABIS[0]).put("fixtureTarget", target).put("fixturePort", port)
                    .put("scope", "isolated emulator NAT; no physical PS5 or real LAN broadcast acceptance");

            JSONObject prior = NativeEngine.INSTANCE.console("console.status", new JSONObject());
            require(!prior.optBoolean("busy"), "no unrelated console operation is running");
            File data = new File(app.getCacheDir(), "instrumentation-console-discovery");
            JSONObject configured = NativeEngine.INSTANCE.console("console.configure", new JSONObject()
                    .put("dataDir", data.getCanonicalPath()).put("localControlPort", 11004)
                    .put("localDataPort", 11005).put("localDiscoveryPort", 11006));
            app.setConsoleState(configured);
            app.setConsoleConfigured(true);

            ConsoleNetworkProfile profile = app.getConsoleNetwork().refresh(target);
            require(profile != null, "LinkProperties selects a real Wi-Fi or Ethernet IPv4 network");
            require(!profile.getHandle().isEmpty() && !profile.getInterfaceName().isEmpty(),
                    "selected network contains Android handle and interface name");
            JSONObject profileJSON = networkJSON(profile);
            require(profileJSON.getJSONArray("localAddresses").length() > 0,
                    "native network provides local addresses and prefix lengths");
            report.put("nativeBefore", app.getConsoleNetwork().summary());
            NativeEngine.INSTANCE.console("console.network", profileJSON);
            check("native_network", "passed", profileJSON);

            // A visible activity is necessary for Android's legitimate foreground-service start.
            Intent intent = new Intent(getTargetContext(), MainActivity.class)
                    .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TOP);
            visibleActivity = startActivitySync(intent);
            waitForIdleSync();
            SystemClock.sleep(350);

            JSONObject unicast = discover(target, port, timeoutMs);
            JSONObject diagnostic = unicast.optJSONObject("discoveryDiagnostics");
            require(diagnostic != null, "Go discovery returns runtime diagnostics");
            require(diagnostic.optLong("sendSuccess") > 0, "NDK-bound UDP socket actually sends a probe");
            require(diagnostic.optLong("received") > 0 && diagnostic.optLong("parsed") > 0,
                    "target application receives and parses the fixture response");
            require(diagnostic.optLong("rejected") > 0, "malformed fixture packet remains visible as a rejected packet");
            require(hasHost(unicast.optJSONArray("consoles"), expectedHostId), "fixture host appears in the native console list");
            JSONArray routes = diagnostic.optJSONArray("routes");
            require(routes != null && routes.length() > 0, "route diagnostics contain the bound source address");
            require(!routes.getJSONObject(0).optString("localAddress").equals("0.0.0.0"),
                    "configured network does not silently fall back to a wildcard listener");
            require(routes.getJSONObject(0).optString("interfaceName").equals(profile.getInterfaceName()),
                    "Go route preserves the native selected interface");
            check("unicast_fixture", "passed", unicast);

            if (!"false".equals(arguments.getString("runBroadcast", "true"))) {
                JSONObject broadcast = discover("", port, timeoutMs);
                JSONObject broadcastDiagnostic = broadcast.optJSONObject("discoveryDiagnostics");
                require(broadcastDiagnostic != null, "broadcast attempt preserves runtime diagnostics");
                require(broadcastDiagnostic.optLong("sendSuccess") > 0 || broadcastDiagnostic.optJSONArray("errors").length() > 0,
                        "broadcast attempt records a send or a concrete socket failure");
                check("emulator_broadcast_attempt", "observed_only", broadcast);
            }

            // Intentionally use an impossible native network ID. A selected-network bind failure
            // must be visible; the core must not fall back to another process/default network.
            JSONObject invalid = new JSONObject(profileJSON.toString()).put("androidNetworkHandle", "18446744073709551615");
            JSONObject invalidOutcome;
            try {
                NativeEngine.INSTANCE.console("console.network", invalid);
                invalidOutcome = NativeEngine.INSTANCE.console("console.discover", new JSONObject()
                        .put("target", target).put("discoveryPort", port).put("timeoutMs", 400));
                invalidOutcome = awaitFinished(invalidOutcome);
                JSONObject invalidDiagnostic = invalidOutcome.optJSONObject("discoveryDiagnostics");
                require(invalidDiagnostic != null && invalidDiagnostic.optJSONArray("errors") != null
                                && invalidDiagnostic.optJSONArray("errors").length() > 0,
                        "invalid Android network handle yields concrete bind diagnostics");
                require(invalidDiagnostic.optLong("sendSuccess") == 0,
                        "failed selected-network binding sends no fallback probe");
            } finally {
                NativeEngine.INSTANCE.console("console.network", profileJSON);
            }
            check("invalid_network_no_fallback", "passed", invalidOutcome);
            check("privileged_udp_bind_probe", "observed_only", privilegedPortProbe(profile));
            report.put("nativeAfter", app.getConsoleNetwork().summary())
                    .put("productionReport", new JSONObject(app.getConsoleNetwork().report(
                            NativeEngine.INSTANCE.console("console.status", new JSONObject()))));
            require(!new JSONObject(app.getConsoleNetwork().report(NativeEngine.INSTANCE.console("console.status", new JSONObject())))
                    .getJSONObject("native").getJSONObject("lease").optBoolean("active"),
                    "completed discovery releases its native radio/network lease");
            report.put("passed", true);
            resultCode = Activity.RESULT_OK;
        } catch (Throwable error) {
            try { report.put("passed", false).put("error", error.getClass().getName() + ": " + error.getMessage()); }
            catch (Exception ignored) { /* JSONObject string insertion cannot normally fail. */ }
            result.putString("failure", error.toString());
        } finally {
            try {
                report.put("checks", checks);
                if (app != null) {
                    JSONObject status = NativeEngine.INSTANCE.console("console.status", new JSONObject());
                    if (status.optBoolean("busy")) NativeEngine.INSTANCE.console("console.cancel", new JSONObject());
                    app.getConsoleNetwork().observe(NativeEngine.INSTANCE.console("console.status", new JSONObject()));
                    File output = new File(app.getFilesDir(), "discovery-runtime-report.json");
                    try (FileOutputStream stream = new FileOutputStream(output)) {
                        stream.write(report.toString(2).getBytes(StandardCharsets.UTF_8));
                    }
                    result.putString("reportPath", output.getAbsolutePath());
                }
                result.putString("report", report.toString());
            } catch (Throwable error) {
                resultCode = Activity.RESULT_CANCELED;
                result.putString("reportError", error.toString());
            }
            if (visibleActivity != null) {
                Activity closing = visibleActivity;
                runOnMainSync(closing::finish);
            }
            finish(resultCode, result);
        }
    }

    private JSONObject discover(String target, int port, int timeoutMs) throws Exception {
        JSONObject started = app.getConsoleNetwork().execute("console.discover", new JSONObject().put("target", target)
                .put("discoveryPort", port).put("timeoutMs", timeoutMs), target, () -> false);
        JSONObject during = new JSONObject(app.getConsoleNetwork().report(started));
        JSONObject nativeNetwork = during.getJSONObject("native");
        JSONObject lease = nativeNetwork.getJSONObject("lease");
        if (started.optBoolean("busy")) {
            require(lease.optBoolean("active"), "running discovery owns the native network lease");
            if ("wifi".equals(nativeNetwork.getJSONObject("selected").optString("transport"))) {
                require(lease.optBoolean("wifiHeld") && lease.optBoolean("multicastHeld"),
                        "Wi-Fi discovery holds both radio and multicast locks");
            }
        }
        check(target.isEmpty() ? "broadcast_active_lease" : "unicast_active_lease", "passed", lease);
        return awaitFinished(started);
    }

    private JSONObject awaitFinished(JSONObject status) throws Exception {
        long deadline = SystemClock.elapsedRealtime() + 15000;
        while (status.optBoolean("busy")) {
            require(SystemClock.elapsedRealtime() < deadline, "console operation finishes within bounded deadline");
            SystemClock.sleep(100);
            status = NativeEngine.INSTANCE.console("console.status", new JSONObject());
            app.getConsoleNetwork().observe(status);
        }
        return status;
    }

    private static JSONObject networkJSON(ConsoleNetworkProfile profile) throws Exception {
        JSONArray addresses = new JSONArray();
        for (ConsoleLocalAddress address : profile.getAddresses()) {
            addresses.put(new JSONObject().put("address", address.getAddress()).put("prefixLength", address.getPrefixLength()));
        }
        return new JSONObject().put("androidNetworkHandle", profile.getHandle())
                .put("interfaceName", profile.getInterfaceName()).put("localAddresses", addresses);
    }

    private static boolean hasHost(JSONArray consoles, String hostId) throws Exception {
        if (consoles == null) return false;
        for (int index = 0; index < consoles.length(); index++) {
            if (hostId.equalsIgnoreCase(consoles.getJSONObject(index).optString("hostId"))) return true;
        }
        return false;
    }

    private static JSONObject privilegedPortProbe(ConsoleNetworkProfile profile) throws Exception {
        JSONObject outcome = new JSONObject().put("attempt", "ordinary app UID UDP bind to privileged port 7")
                .put("note", "observes this kernel's actual policy; does not grant/revoke permissions or assert EPERM when unavailable");
        String source = "";
        for (ConsoleLocalAddress address : profile.getAddresses()) {
            if (!address.getAddress().contains(":")) { source = address.getAddress(); break; }
        }
        try (DatagramSocket socket = new DatagramSocket(null)) {
            socket.bind(new InetSocketAddress(InetAddress.getByName(source), 7));
            outcome.put("outcome", "allowed");
        } catch (Exception error) {
            outcome.put("outcome", "denied_or_unavailable").put("error", error.toString());
        }
        return outcome;
    }

    private void check(String name, String outcome, JSONObject data) throws Exception {
        checks.put(new JSONObject().put("name", name).put("outcome", outcome).put("data", data));
    }

    private static void require(boolean condition, String message) {
        if (!condition) throw new AssertionError(message);
    }
}
