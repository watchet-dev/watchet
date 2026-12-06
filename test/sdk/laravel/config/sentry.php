<?php

declare(strict_types=1);

return [
    'dsn' => env('SENTRY_LARAVEL_DSN'),
    'environment' => 'fixture',
    'release' => 'r1',
    'server_name' => 'fixture',
    'send_default_pii' => true,
    'http_compression' => true,
];
