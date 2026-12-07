<?php

use Illuminate\Support\Facades\Route;

Route::get('/user', function () {
    return response()->json([
        'id' => 1001,
        'username' => 'alice_dev',
        'email' => 'alice@example.com',
        'role' => 'member',
        'active' => true,
    ]);
});
