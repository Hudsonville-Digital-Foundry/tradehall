// Files email sent to a security address in Tradehall and forwards a copy to an inbox, so a report
// isn't lost when either side is down. Setup: docs/security-reports.md.
//
// TRADEHALL_URL     the portal's address, such as https://portal.example.com
// TRADEHALL_TOKEN   (secret) the token from Settings > Integrations > Security reports
// FORWARD_TO        a verified Email Routing destination address

export default {
    async email(message, env) {
        const filed = await file(message, env);

        try {
            await message.forward(env.FORWARD_TO, new Headers({ 'X-Tradehall-Filed': filed ? 'yes' : 'no' }));
        } catch (error) {
            console.error('Could not forward the report', error);
            // Neither copy got through. Throwing answers with a temporary error, so the sender's
            // mail server tries again.
            if (!filed) throw error;
        }
    },
};

async function file(message, env) {
    try {
        const res = await fetch(new URL('/security/inbound-email', env.TRADEHALL_URL), {
            method: 'POST',
            headers: {
                Authorization: `Bearer ${env.TRADEHALL_TOKEN}`,
                'Content-Type': 'message/rfc822',
                'X-Envelope-To': message.to,
            },
            body: await new Response(message.raw).arrayBuffer(),
            redirect: 'manual',
            signal: AbortSignal.timeout(15_000),
        });
        if (res.status === 200) return true;
        console.error(`Tradehall answered ${res.status}`);
    } catch (error) {
        console.error('Could not reach Tradehall', error);
    }

    return false;
}
