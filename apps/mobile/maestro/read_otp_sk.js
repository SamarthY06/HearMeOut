// Maestro runScript: poll a tiny local HTTP server for the OTP.
// The server runs on the host (started by full_test.sh), serving the OTP
// extracted from Docker server logs.
var maxWait = 200;
var code = null;

for (var i = 0; i < maxWait; i++) {
    try {
        var response = http.get("http://localhost:9878/otp");
        if (response.ok && response.body && response.body.trim().length >= 4) {
            code = response.body.trim();
            break;
        }
    } catch (e) {
        // server not ready or OTP not found yet
    }
}

if (!code || code.length < 4) {
    throw "Could not retrieve OTP from http://localhost:9878/otp after " + maxWait + " attempts";
}

output.OTP_CODE = code;
