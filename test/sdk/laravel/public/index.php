<?php

declare(strict_types=1);

use Illuminate\Foundation\Application;
use Illuminate\Foundation\Configuration\Exceptions;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\Route;
use Sentry\Laravel\Integration;
use Sentry\State\Scope;

require dirname(__DIR__) . '/vendor/autoload.php';

$app = Application::configure(basePath: dirname(__DIR__))
    ->withRouting(using: static function (): void {
        Route::get('/boom', static function (): never {
            throw new RuntimeException('Synthetic Laravel error');
        });

        Route::get('/boom-chained', static function (): never {
            throw new RuntimeException('Synthetic outer error', previous: new LogicException('Synthetic inner error'));
        });

        Route::get('/message', static function () {
            Sentry\captureMessage('Synthetic Laravel message');
            return response()->json(['sent' => true]);
        });

        Route::post('/private', static function (): never {
            Sentry\configureScope(static function (Scope $scope): void {
                $scope->setUser(['id' => 'fixture-user', 'email' => config('fixture.email'), 'ip_address' => '127.0.0.1']);
            });
            throw new RuntimeException('Synthetic privacy check');
        });
    })
    ->withExceptions(static function (Exceptions $exceptions): void {
        Integration::handles($exceptions);
    })->create();

$app->handleRequest(Request::capture());
