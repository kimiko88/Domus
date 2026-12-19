package com.domus.app.presentation.screens

import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.domus.app.presentation.theme.CyanAccent
import com.domus.app.presentation.theme.IndigoPrimary
import com.domus.app.data.network.HubEndpointPolicy
import com.domus.app.data.network.normalizeFingerprint
import com.domus.app.data.network.probeHubCertificate
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

@Composable
fun LoginScreen(
    onLogin: (String, String, String, String?) -> Unit,
    onDiscoverLan: () -> Unit,
    discoveredHubUrl: String?,
    isLoading: Boolean,
    errorMessage: String?,
    requiresTwoFactor: Boolean = false,
    modifier: Modifier = Modifier,
    pinnedFingerprintFor: (String) -> String? = { null },
    onConfirmHubPin: (String, String) -> Unit = { _, _ -> }
) {
    // No default hub address: empty until discovery (pairing) or manual entry.
    var hubUrl by remember { mutableStateOf(discoveredHubUrl ?: "") }
    var username by remember { mutableStateOf("admin") }
    var password by remember { mutableStateOf("") }
    var twoFactorCode by remember { mutableStateOf("") }
    var pairingError by remember { mutableStateOf<String?>(null) }
    var pendingPairing by remember { mutableStateOf<Pair<String, String>?>(null) }
    var isProbing by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()

    fun attemptLogin() {
        val endpoint = HubEndpointPolicy.normalizeSecureEndpoint(hubUrl)
        if (endpoint == null) {
            pairingError = "Indirizzo non sicuro: usa HTTPS (es. https://192.168.1.50:8081). HTTP verso la LAN non è consentito."
            return
        }
        pairingError = null
        isProbing = true
        scope.launch {
            // Read the hub certificate WITHOUT sending credentials, then
            // require explicit fingerprint confirmation on first pairing
            // (mDNS/manual address alone is not trust).
            val probe = try {
                withContext(Dispatchers.IO) { probeHubCertificate(endpoint) }
            } catch (e: Exception) {
                isProbing = false
                pairingError = "Impossibile verificare il certificato dell'hub: ${e.message ?: "connessione TLS fallita"}"
                return@launch
            }
            isProbing = false
            val existingPin = normalizeFingerprint(pinnedFingerprintFor(endpoint))
            when {
                existingPin != null && existingPin != probe.fingerprintSha256 ->
                    pairingError = "Il certificato dell'hub è cambiato rispetto all'accoppiamento. " +
                        "Accesso bloccato: ri-accoppia solo se hai sostituito il certificato."
                probe.systemTrusted || existingPin == probe.fingerprintSha256 ->
                    onLogin(endpoint, username, password, twoFactorCode.takeIf { requiresTwoFactor })
                else -> pendingPairing = endpoint to probe.fingerprintSha256
            }
        }
    }
    LaunchedEffect(discoveredHubUrl) {
        if (!discoveredHubUrl.isNullOrBlank()) {
            hubUrl = discoveredHubUrl
        }
    }

    Box(
        modifier = modifier
            .fillMaxSize()
            .padding(24.dp),
        contentAlignment = Alignment.Center
    ) {
        Card(
            shape = RoundedCornerShape(24.dp),
            colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface),
            elevation = CardDefaults.cardElevation(defaultElevation = 6.dp),
            modifier = Modifier.fillMaxWidth()
        ) {
            Column(
                horizontalAlignment = Alignment.CenterHorizontally,
                modifier = Modifier.padding(24.dp)
            ) {
                Text(
                    "Domus Companion",
                    fontWeight = FontWeight.Black,
                    fontSize = 24.sp,
                    color = MaterialTheme.colorScheme.onSurface
                )
                Text(
                    "Connettiti al tuo hub domestico",
                    fontSize = 13.sp,
                    color = MaterialTheme.colorScheme.onSurface.copy(alpha = 0.6f)
                )

                Spacer(modifier = Modifier.height(24.dp))

                OutlinedTextField(
                    value = hubUrl,
                    onValueChange = { hubUrl = it },
                    label = { Text("Indirizzo Hub HTTPS (es. https://192.168.1.50:8081)") },
                    singleLine = true,
                    shape = RoundedCornerShape(12.dp),
                    modifier = Modifier.fillMaxWidth()
                )

                Spacer(modifier = Modifier.height(8.dp))

                OutlinedButton(
                    onClick = onDiscoverLan,
                    shape = RoundedCornerShape(12.dp),
                    modifier = Modifier.fillMaxWidth()
                ) {
                    Text("🔍 Trova Hub in LAN (Zero-Config mDNS)")
                }

                Spacer(modifier = Modifier.height(16.dp))

                OutlinedTextField(
                    value = username,
                    onValueChange = { username = it },
                    label = { Text("Nome Utente") },
                    singleLine = true,
                    shape = RoundedCornerShape(12.dp),
                    modifier = Modifier.fillMaxWidth()
                )

                Spacer(modifier = Modifier.height(12.dp))

                OutlinedTextField(
                    value = password,
                    onValueChange = { password = it },
                    label = { Text("Password") },
                    visualTransformation = PasswordVisualTransformation(),
                    singleLine = true,
                    shape = RoundedCornerShape(12.dp),
                    modifier = Modifier.fillMaxWidth()
                )

                if (requiresTwoFactor) {
                    Spacer(modifier = Modifier.height(12.dp))
                    OutlinedTextField(
                        value = twoFactorCode,
                        onValueChange = { twoFactorCode = it.trim().take(32) },
                        label = { Text("Codice 2FA / recupero") },
                        singleLine = true,
                        shape = RoundedCornerShape(12.dp),
                        modifier = Modifier.fillMaxWidth()
                    )
                }

                if (!pairingError.isNullOrBlank()) {
                    Spacer(modifier = Modifier.height(12.dp))
                    Text(
                        text = pairingError!!,
                        color = MaterialTheme.colorScheme.error,
                        fontSize = 12.sp,
                        fontWeight = FontWeight.SemiBold
                    )
                }

                if (!errorMessage.isNullOrBlank()) {
                    Spacer(modifier = Modifier.height(12.dp))
                    Text(
                        text = errorMessage,
                        color = MaterialTheme.colorScheme.error,
                        fontSize = 12.sp,
                        fontWeight = FontWeight.SemiBold
                    )
                }

                Spacer(modifier = Modifier.height(24.dp))

                Button(
                    onClick = { attemptLogin() },
                    enabled = !isLoading && !isProbing && username.isNotBlank() && password.isNotBlank() && hubUrl.isNotBlank(),
                    shape = RoundedCornerShape(12.dp),
                    colors = ButtonDefaults.buttonColors(containerColor = IndigoPrimary),
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(50.dp)
                ) {
                    if (isLoading || isProbing) {
                        CircularProgressIndicator(color = CyanAccent, modifier = Modifier.size(24.dp))
                    } else {
                        Text("Accedi all'Hub", fontWeight = FontWeight.Bold, fontSize = 15.sp)
                    }
                }
            }
        }
    }

    pendingPairing?.let { (endpoint, fingerprint) ->
        AlertDialog(
            onDismissRequest = { pendingPairing = null },
            title = { Text("Conferma hub Domus") },
            text = {
                Text(
                    "Stai accoppiando questo hub per la prima volta.\n\n" +
                        "Indirizzo: $endpoint\n" +
                        "Impronta certificato TLS (SHA-256):\n$fingerprint\n\n" +
                        "Confrontala con quella mostrata dall'hub/installer. " +
                        "La password verrà inviata solo dopo la conferma e " +
                        "l'impronta sarà ricordata per le connessioni future."
                )
            },
            confirmButton = {
                Button(onClick = {
                    onConfirmHubPin(endpoint, fingerprint)
                    pendingPairing = null
                    onLogin(endpoint, username, password, twoFactorCode.takeIf { requiresTwoFactor })
                }) { Text("Conferma e accedi") }
            },
            dismissButton = {
                OutlinedButton(onClick = { pendingPairing = null }) { Text("Annulla") }
            }
        )
    }
}
