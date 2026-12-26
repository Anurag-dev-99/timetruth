package com.timetruth.app

import org.json.JSONObject
import java.net.DatagramPacket
import java.net.DatagramSocket
import java.net.InetAddress
import java.net.NetworkInterface
import java.net.SocketTimeoutException

data class DiscoveredPc(
    val host: String,
    val port: Int,
    val name: String
)

object LanDiscovery {
    private const val DISCOVERY_PORT = 9868
    private const val DISCOVERY_REQUEST = "TIMETRUTH_DISCOVER_V1"

    fun discover(timeoutMs: Int = 1800): List<DiscoveredPc> {
        val found = linkedMapOf<String, DiscoveredPc>()
        val payload = DISCOVERY_REQUEST.toByteArray(Charsets.UTF_8)

        DatagramSocket().use { socket ->
            socket.broadcast = true
            socket.soTimeout = 350

            val targets = collectBroadcastAddresses()
            for (addr in targets) {
                try {
                    val pkt = DatagramPacket(payload, payload.size, addr, DISCOVERY_PORT)
                    socket.send(pkt)
                } catch (_: Exception) {
                }
            }

            val deadline = System.currentTimeMillis() + timeoutMs
            val buf = ByteArray(1024)
            while (System.currentTimeMillis() < deadline) {
                try {
                    val resp = DatagramPacket(buf, buf.size)
                    socket.receive(resp)
                    val text = String(resp.data, 0, resp.length, Charsets.UTF_8).trim()
                    val json = JSONObject(text)
                    if (json.optString("app") == "timetruth") {
                        val ip = resp.address.hostAddress ?: continue
                        val port = json.optInt("port", 9867)
                        val name = json.optString("name", "Windows PC")
                        found["$ip:$port"] = DiscoveredPc(ip, port, name)
                    }
                } catch (_: SocketTimeoutException) {
                    // keep waiting until overall deadline
                } catch (_: Exception) {
                }
            }
        }
        return found.values.toList()
    }

    private fun collectBroadcastAddresses(): List<InetAddress> {
        val out = linkedSetOf<InetAddress>()
        try {
            out.add(InetAddress.getByName("255.255.255.255"))
        } catch (_: Exception) {
        }
        try {
            val ifaces = NetworkInterface.getNetworkInterfaces()
            while (ifaces != null && ifaces.hasMoreElements()) {
                val iface = ifaces.nextElement()
                if (!iface.isUp || iface.isLoopback) continue
                for (ia in iface.interfaceAddresses) {
                    val bcast = ia.broadcast ?: continue
                    out.add(bcast)
                }
            }
        } catch (_: Exception) {
        }
        return out.toList()
    }
}
