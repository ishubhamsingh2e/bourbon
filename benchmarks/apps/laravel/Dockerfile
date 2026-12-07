FROM php:8.3-cli
RUN apt-get update && apt-get install -y --no-install-recommends git unzip libzip-dev \
    && docker-php-ext-install zip \
    && rm -rf /var/lib/apt/lists/*
COPY --from=composer:2 /usr/bin/composer /usr/bin/composer
WORKDIR /app
RUN composer create-project laravel/laravel . --prefer-dist --no-interaction
COPY routes/api.php ./routes/api.php
COPY bootstrap/app.php ./bootstrap/app.php
EXPOSE 8080
ENTRYPOINT ["php", "artisan", "serve", "--host=0.0.0.0", "--port=8080"]
